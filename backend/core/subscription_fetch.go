package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"NeoBox/backend/i18n"
)

var errSubBlocked = errors.New("returned HTML or empty data")

// SubscriptionUserInfo holds quota and expiration metadata extracted from the
// "Subscription-Userinfo" HTTP response header supplied by proxy panel providers.
type SubscriptionUserInfo struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	Total    int64 `json:"total"`
	Expire   int64 `json:"expire"`
}

// SubscriptionPayload contains parsed server links alongside subscription quota metadata.
type SubscriptionPayload struct {
	Links    []string              `json:"links"`
	UserInfo *SubscriptionUserInfo `json:"userInfo,omitempty"`
}

// ParseSubscriptionUserInfo parses a "Subscription-Userinfo" header string.
func ParseSubscriptionUserInfo(header string) *SubscriptionUserInfo {
	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return nil
	}

	info := &SubscriptionUserInfo{}
	foundAny := false

	for _, part := range strings.Split(trimmed, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(kv[0]))
		val, err := strconv.ParseInt(strings.TrimSpace(kv[1]), 10, 64)
		if err != nil || val < 0 {
			continue
		}

		switch key {
		case "upload":
			info.Upload = val
			foundAny = true
		case "download":
			info.Download = val
			foundAny = true
		case "total":
			info.Total = val
			foundAny = true
		case "expire":
			info.Expire = val
			foundAny = true
		}
	}

	if !foundAny {
		return nil
	}
	return info
}

func fetchSubscriptionBodyWithInfo(ctx context.Context, client *http.Client, subURL, userAgent string) ([]byte, *SubscriptionUserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", subURL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	var userInfo *SubscriptionUserInfo
	if rawInfo := resp.Header.Get("Subscription-Userinfo"); rawInfo != "" {
		userInfo = ParseSubscriptionUserInfo(rawInfo)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 20*1024*1024))
	if err != nil {
		return nil, nil, fmt.Errorf("response read error: %w", err)
	}

	sniffLen := len(body)
	if sniffLen > 1024 {
		sniffLen = 1024
	}
	sniffHeader := bytes.ToLower(bytes.TrimSpace(body[:sniffLen]))
	if len(sniffHeader) == 0 ||
		bytes.Contains(sniffHeader, []byte("<html")) ||
		bytes.Contains(sniffHeader, []byte("<!doctype html")) ||
		bytes.Contains(sniffHeader, []byte("<script")) {
		return nil, nil, errSubBlocked
	}
	return body, userInfo, nil
}

// FetchSubscription loads subscription contents using background context.
func FetchSubscription(subURL string) ([]string, error) {
	return FetchSubscriptionContext(context.Background(), subURL)
}

// FetchSubscriptionContext loads subscription contents with context cancellation support and SSRF protection.
func FetchSubscriptionContext(ctx context.Context, subURL string) ([]string, error) {
	payload, err := FetchSubscriptionPayloadContext(ctx, subURL)
	if err != nil {
		return nil, err
	}
	return payload.Links, nil
}

// FetchSubscriptionPayloadContext loads subscription contents and extracts Subscription-Userinfo
// with context cancellation support and hardened SSRF protection.
func FetchSubscriptionPayloadContext(ctx context.Context, subURL string) (*SubscriptionPayload, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	trimmedURL := strings.TrimSpace(subURL)
	if len(trimmedURL) > maxLinkLength {
		return nil, errors.New(i18n.T(i18n.ErrSubURLTooLong, maxLinkLength))
	}

	trimmedURL = strings.ReplaceAll(trimmedURL, " ", "%20")
	trimmedURL = strings.ReplaceAll(trimmedURL, "\t", "%09")
	if len(trimmedURL) > maxLinkLength {
		return nil, errors.New(i18n.T(i18n.ErrSubURLTooLong, maxLinkLength))
	}
	lowerURL := strings.ToLower(trimmedURL)

	if IsProxyLink(trimmedURL) {
		return &SubscriptionPayload{Links: []string{trimmedURL}}, nil
	}

	if strings.HasPrefix(lowerURL, "http://") && !isAllowInsecureHTTP(ctx) {
		return nil, errors.New(i18n.T(i18n.ErrSubURLNotSecure))
	}

	parsedURL, err := url.Parse(trimmedURL)
	if err != nil {
		return nil, fmt.Errorf("invalid subscription URL: %w", err)
	}

	scheme := strings.ToLower(parsedURL.Scheme)
	if scheme != "https" && !(scheme == "http" && isAllowInsecureHTTP(ctx)) {
		return nil, errors.New(i18n.T(i18n.ErrSubURLNotSecure))
	}

	if err := resolveAndVerifyPublicIPs(ctx, parsedURL.Hostname()); err != nil {
		return nil, err
	}

	safeDialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: safeDialControl,
	}

	type transport struct {
		name   string
		client *http.Client
	}
	var transports []transport
	if proxyURL, err := url.Parse("http://" + ProxyListenAddr); err == nil {
		proxyDialer := &net.Dialer{Timeout: 10 * time.Second}
		baseProxyTransport := &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
			DialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
				if addr != ProxyListenAddr {
					return nil, fmt.Errorf("ssrf guard: proxy transport may only dial %s, got %s", ProxyListenAddr, addr)
				}
				return proxyDialer.DialContext(dialCtx, network, addr)
			},
			TLSClientConfig:     SecureTLSConfig(""),
			TLSHandshakeTimeout: 10 * time.Second,
		}
		transports = append(transports, transport{"proxy", &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: refuseInsecureRedirect,
			Transport:     &ssrfGuardedTransport{base: baseProxyTransport},
		}})
	}
	transports = append(transports, transport{"direct", &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: refuseInsecureRedirect,
		Transport: &http.Transport{
			DialContext:         safeDialer.DialContext,
			TLSClientConfig:     SecureTLSConfig(""),
			TLSHandshakeTimeout: 10 * time.Second,
		},
	}})
	defer func() {
		for _, t := range transports {
			if c, ok := t.client.Transport.(interface{ CloseIdleConnections() }); ok {
				c.CloseIdleConnections()
			}
		}
	}()

	userAgents := []string{getRandomUserAgent(), subscriptionClientUA}

	var bodyBytes []byte
	var userInfo *SubscriptionUserInfo
	var fetchErrs []string
	anyBlocked := false

fetch:
	for _, t := range transports {
		for _, ua := range userAgents {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			body, uInfo, err := fetchSubscriptionBodyWithInfo(ctx, t.client, trimmedURL, ua)
			if err == nil {
				bodyBytes = body
				userInfo = uInfo
				break fetch
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, err
			}
			fetchErrs = append(fetchErrs, fmt.Sprintf("%s: %v", t.name, err))
			if !errors.Is(err, errSubBlocked) {
				break
			}
			anyBlocked = true
		}
	}

	if bodyBytes == nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if anyBlocked {
			return nil, errors.New(i18n.T(i18n.ErrSubBlockedByHost))
		}
		return nil, errors.New(i18n.T(i18n.ErrSubUnreachable, strings.Join(fetchErrs, "; ")))
	}
	return parseSubscriptionBody(bodyBytes, userInfo)
}

func parseSubscriptionBody(bodyBytes []byte, userInfo *SubscriptionUserInfo) (*SubscriptionPayload, error) {
	rawData := strings.TrimSpace(string(bodyBytes))

	if strings.HasPrefix(rawData, "[") && strings.HasSuffix(rawData, "]") {
		if links := parseXrayExtJSON(bodyBytes); len(links) > 0 {
			return &SubscriptionPayload{Links: links, UserInfo: userInfo}, nil
		}
	}

	if strings.HasPrefix(rawData, "{") || strings.HasPrefix(rawData, "[") {
		if links := parseSingboxOutbounds(bodyBytes); len(links) > 0 {
			return &SubscriptionPayload{Links: links, UserInfo: userInfo}, nil
		}
	}

	if looksLikeClashYAML(rawData) {
		if links := parseClashYAML(bodyBytes); len(links) > 0 {
			return &SubscriptionPayload{Links: links, UserInfo: userInfo}, nil
		}
	}

	cleanRawData := strings.ReplaceAll(rawData, "\r", "")
	cleanRawData = strings.ReplaceAll(cleanRawData, "\n", "")
	cleanRawData = strings.ReplaceAll(cleanRawData, " ", "")
	cleanRawData = strings.ReplaceAll(cleanRawData, "\t", "")

	if !strings.Contains(cleanRawData, "://") && cleanRawData != "" {
		if decodedBytes, err := decodeBase64Any(cleanRawData); err == nil {
			rawData = string(decodedBytes)
		}
	}

	var parsedLinks []string
	for _, line := range strings.Split(rawData, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if IsProxyLink(trimmed) {
			parsedLinks = append(parsedLinks, trimmed)
			continue
		}
		if decodedBytes, err := decodeBase64Any(trimmed); err == nil {
			for _, subLine := range strings.Split(string(decodedBytes), "\n") {
				subTrimmed := strings.TrimSpace(subLine)
				if IsProxyLink(subTrimmed) {
					parsedLinks = append(parsedLinks, subTrimmed)
				}
			}
		}
	}

	if len(parsedLinks) == 0 {
		return nil, errors.New(i18n.T(i18n.ErrSubNoNodes))
	}
	return &SubscriptionPayload{Links: parsedLinks, UserInfo: userInfo}, nil
}
