package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"NeoBox/backend/core"
	"NeoBox/backend/i18n"
	"NeoBox/backend/security"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Update checking and installation: querying the GitHub release API,
// verifying the release signature and running the installer.

// currentVersion is the application version. Update this before each release.
// It lives here rather than inline in CheckUpdates so preparing a release does
// not depend on remembering to edit a string buried in a function body.
const currentVersion = "1.9.6"

// currentCodename is the official build/release code for v1.9.6: "NBX-196-CORE",
// representing sing-box v1.14.12 (CVE-2026-161951), hardened link parsing, and Preact/Vite 8 modernization.
const currentCodename = "NBX-196-CORE"

// maxUpdateSize caps an installer download. The real installer is a few tens of
// megabytes; the limit only exists so a hostile or broken server cannot stream
// unbounded data onto the user's disk.
const maxUpdateSize = 256 * 1024 * 1024

// GetAppVersion exposes the compiled-in version to the UI. The title bar reads
// it from here instead of carrying its own copy, so the number the user sees can
// never drift from the one CheckUpdates compares against the GitHub release.
func (s *AppService) GetAppVersion() string {
	return currentVersion
}

func (s *AppService) getAppCodename() string {
	return currentCodename
}

var updateCheckURL = "https://api.github.com/repos/Dvarais/NeoBox/releases/latest"
var updateHTTPClient = func(timeout time.Duration, checkRedirect func(*http.Request, []*http.Request) error) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: checkRedirect,
		Transport:     core.DefaultTransport(),
	}
}

// CheckUpdates queries GitHub API to check if a new version is available.
func (s *AppService) CheckUpdates() map[string]interface{} {
	response := map[string]interface{}{"available": false}

	client := updateHTTPClient(5*time.Second, nil)
	req, err := http.NewRequest("GET", updateCheckURL, nil)
	if err != nil {
		response["error"] = fmt.Sprintf("failed to build update request: %v", err)
		return response
	}
	req.Header.Set("User-Agent", "NeoBox-App")

	resp, err := client.Do(req)
	if err != nil {
		response["error"] = fmt.Sprintf("update check failed: %v", err)
		return response
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		response["error"] = fmt.Sprintf("update server returned HTTP %d", resp.StatusCode)
		return response
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1*1024*1024)) // 1 MB limit
	if err != nil {
		response["error"] = fmt.Sprintf("failed to read update response: %v", err)
		return response
	}

	var releaseInfo map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &releaseInfo); err != nil {
		response["error"] = fmt.Sprintf("invalid update response JSON: %v", err)
		return response
	}

	latestTag, _ := releaseInfo["tag_name"].(string)
	// TrimPrefix, not Replace: Replace(tag, "v", "", 1) strips the first "v"
	// anywhere in the string, so a tag like "version-2" became "ersion-2".
	latestVersion := strings.TrimPrefix(strings.TrimSpace(latestTag), "v")
	if s.isNewer(latestVersion, currentVersion) {
		htmlURL, _ := releaseInfo["html_url"].(string)
		body, _ := releaseInfo["body"].(string)

		response["available"] = true
		response["version"] = latestVersion
		response["url"] = htmlURL
		response["body"] = body

		// Extract download URL for the Windows .exe installer, prioritizing the setup/installer package.
		// Only Windows gets an in-app install: elsewhere the .exe would be
		// downloaded and handed to xdg-open, so the response carries no
		// downloadUrl and the frontend opens the release page instead.
		if assets, ok := releaseInfo["assets"].([]interface{}); ok && runtime.GOOS == "windows" {
			var fallbackURL string
			var fallbackName string
			var exeURL string
			var exeName string

			for _, assetVal := range assets {
				if asset, ok := assetVal.(map[string]interface{}); ok {
					name, _ := asset["name"].(string)
					url, _ := asset["browser_download_url"].(string)
					nameLower := strings.ToLower(name)
					if strings.HasSuffix(nameLower, ".exe") {
						if strings.Contains(nameLower, "setup") || strings.Contains(nameLower, "installer") {
							exeURL = url
							exeName = name
							fallbackURL = "" // Found the preferred setup installer
							break
						} else if fallbackURL == "" {
							fallbackURL = url
							fallbackName = name
						}
					}
				}
			}
			if fallbackURL != "" {
				exeURL = fallbackURL
				exeName = fallbackName
			}

			if exeURL != "" {
				// An in-app install is offered only when a valid release signature
				// is available. Without one the response deliberately carries no
				// downloadUrl, and the frontend falls back to opening the release
				// page so the user downloads through the browser instead — see the
				// !update.downloadUrl branch in showUpdateModal().
				//
				// Publishing downloadUrl without a signature is what made the
				// verification below optional: an attacker able to shape the API
				// response only had to omit the .sig asset to disable it entirely.
				sigHex, sigErr := s.fetchAssetSignature(assets, exeName)
				if sigErr != nil {
					s.logWarn("update", "no in-app install for %s: %v", exeName, sigErr)
					response["signatureMissing"] = true
				} else {
					response["downloadUrl"] = exeURL
					response["assetName"] = exeName
					response["signatureHex"] = sigHex
				}
			}
		}
	}

	return response
}

// fetchAssetSignature locates the "<exeName>.sig" release asset, downloads it
// and returns its contents once they are a well-formed Ed25519 signature.
// Any failure means no in-app install is offered.
func (s *AppService) fetchAssetSignature(assets []interface{}, exeName string) (string, error) {
	sigName := exeName + ".sig"
	for _, assetVal := range assets {
		asset, ok := assetVal.(map[string]interface{})
		if !ok {
			continue
		}
		if name, _ := asset["name"].(string); name != sigName {
			continue
		}

		sigURL, _ := asset["browser_download_url"].(string)
		// The signature URL comes from the same API response as everything else,
		// so it gets the same host check as the installer itself.
		if err := validateUpdateURL(sigURL); err != nil {
			return "", fmt.Errorf("signature asset %s: %w", sigName, err)
		}
		sigHex, err := s.downloadSignatureText(sigURL)
		if err != nil {
			return "", fmt.Errorf("failed to download %s: %w", sigName, err)
		}
		if err := security.ValidateSignatureHex(sigHex); err != nil {
			return "", fmt.Errorf("malformed %s: %w", sigName, err)
		}
		return sigHex, nil
	}
	return "", fmt.Errorf("release asset %s not found", sigName)
}

// validateUpdateURL restricts update traffic to HTTPS on GitHub-controlled hosts.
// This is what stops a tampered API response from pointing either the installer
// or its signature at an attacker-controlled server.
func validateUpdateURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return fmt.Errorf("must use HTTPS, got scheme %q", parsed.Scheme)
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "github.com" ||
		strings.HasSuffix(host, ".github.com") ||
		strings.HasSuffix(host, ".githubusercontent.com") {
		return nil
	}
	return fmt.Errorf("untrusted host %q: expected github.com or githubusercontent.com", host)
}

// keepUpdateRedirectsOnGitHub applies validateUpdateURL to every hop, not only
// to the address the API handed us.
//
// GitHub's own download URLs redirect (to objects.githubusercontent.com), so
// redirects cannot simply be refused — but validating only the first URL means
// a single Location header decides where the installer really comes from, and
// nothing else in the chain was checked. The signature is what stops a hostile
// binary from running; this is what stops it from being fetched at all, and
// keeps the transfer on TLS.
func keepUpdateRedirectsOnGitHub(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	return validateUpdateURL(req.URL.String())
}

// downloadSignatureText downloads the hex signature content from the given URL.
func (s *AppService) downloadSignatureText(downloadURL string) (string, error) {
	client := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: keepUpdateRedirectsOnGitHub,
		Transport:     core.DefaultTransport(),
	}
	req, err := http.NewRequest("GET", downloadURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "NeoBox-App")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("bad status code: %d", resp.StatusCode)
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(string(bodyBytes)), nil
}

// DownloadAndInstallUpdate downloads the installer from the given URL,
// reporting progress to the frontend, verifies its Ed25519 signature,
// and runs it upon successful verification.
func (s *AppService) DownloadAndInstallUpdate(downloadURL string, signatureHex string) error {
	wCtx := s.context()

	if wCtx == nil {
		return fmt.Errorf("wails context is not initialized")
	}

	if err := validateUpdateURL(downloadURL); err != nil {
		return fmt.Errorf("invalid download URL: %w", err)
	}

	if err := security.ValidateSignatureHex(signatureHex); err != nil {
		return fmt.Errorf("refusing to install unsigned update: %w", err)
	}

	if !s.updates.updating.CompareAndSwap(false, true) {
		return fmt.Errorf("update download already in progress")
	}

	tempDir, err := os.MkdirTemp("", "neobox-update-")
	if err != nil {
		s.updates.updating.Store(false)
		return fmt.Errorf("failed to create update directory: %w", err)
	}
	if err := security.ProtectFile(tempDir); err != nil {
		s.logWarn("update", "failed to restrict ACL on update directory: %v", err)
	}
	installerPath := filepath.Join(tempDir, "NeoBox_Setup.exe")

	go func() {
		releaseLock := true
		defer func() {
			if releaseLock {
				s.updates.updating.Store(false)
			}
		}()

		fail := func(message string) {
			_ = os.RemoveAll(tempDir)
			wailsruntime.EventsEmit(wCtx, "update-error", message)
		}

		if err := s.performDownload(wCtx, downloadURL, installerPath); err != nil {
			fail(err.Error())
			return
		}

		if verifyErr := security.VerifyFileSignature(installerPath, signatureHex); verifyErr != nil {
			fail(i18n.T(i18n.ErrSignatureRejected, verifyErr))
			return
		}

		wailsruntime.EventsEmit(wCtx, "update-complete", nil)

		if wCtx.Err() != nil || s.isQuitting() {
			_ = os.RemoveAll(tempDir)
			return
		}

		if err := runInstallerElevated(installerPath); err != nil {
			fail("Failed to start installer: " + err.Error())
			return
		}

		// Installer started successfully; keep updating=true as app exits.
		releaseLock = false
		s.quit()
		wailsruntime.Quit(wCtx)
	}()

	return nil
}

func (s *AppService) performDownload(ctx context.Context, url, destPath string) error {
	client := &http.Client{
		CheckRedirect: keepUpdateRedirectsOnGitHub,
		Transport:     core.DefaultTransport(),
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "NeoBox-App")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bad status: %s", resp.Status)
	}

	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer out.Close()

	totalSize := resp.ContentLength
	if totalSize > maxUpdateSize {
		return fmt.Errorf("update is too large: %d bytes (limit %d)", totalSize, maxUpdateSize)
	}

	buffer := make([]byte, 32*1024)
	var downloaded int64
	var lastPercent int = -1

	for {
		n, err := resp.Body.Read(buffer)
		if n > 0 {
			// Cap the write as well as the advertised size: Content-Length is
			// supplied by the server and a lying one must not fill the user's disk.
			if downloaded+int64(n) > maxUpdateSize {
				return fmt.Errorf("update exceeded the %d byte size limit", maxUpdateSize)
			}
			_, writeErr := out.Write(buffer[:n])
			if writeErr != nil {
				return writeErr
			}
			downloaded += int64(n)

			if totalSize > 0 {
				percentage := int(float64(downloaded) / float64(totalSize) * 100)
				if percentage != lastPercent {
					wailsruntime.EventsEmit(ctx, "update-progress", percentage)
					lastPercent = percentage
				}
			}
		}

		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}
	}

	return nil
}

func (s *AppService) isNewer(latest, current string) bool {
	lParts := parseVersion(latest)
	cParts := parseVersion(current)

	for i := 0; i < len(lParts) || i < len(cParts); i++ {
		l := 0
		c := 0
		if i < len(lParts) {
			l = lParts[i]
		}
		if i < len(cParts) {
			c = cParts[i]
		}
		if l > c {
			return true
		}
		if l < c {
			return false
		}
	}
	return false
}

// parseVersion splits a version string into its numeric components.
//
// Each component keeps only its leading digits, so a pre-release suffix like
// "1.7.1-beta.2" reads as [1 7 1] instead of silently collapsing to [1 7 0] —
// strconv.Atoi("1-beta") fails and returns 0, which made a newer pre-release
// compare as OLDER than the release it follows.
func parseVersion(v string) []int {
	fields := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	parts := make([]int, 0, len(fields))
	for _, field := range fields {
		end := 0
		for end < len(field) && field[end] >= '0' && field[end] <= '9' {
			end++
		}
		if end == 0 {
			// No leading digits at all: nothing comparable follows, so stop rather
			// than treat it as a zero component.
			break
		}
		n, err := strconv.Atoi(field[:end])
		if err != nil {
			break
		}
		parts = append(parts, n)

		if end < len(field) {
			// The field had trailing non-numeric text, as in the "1-beta" of
			// "1.7.1-beta.2". Everything past this point is pre-release metadata,
			// not further version components — without this the trailing ".2"
			// would be read as a fourth component and rank the build too high.
			break
		}
	}
	return parts
}
