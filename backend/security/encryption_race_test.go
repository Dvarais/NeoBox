package security

import (
	"bytes"
	"sync"
	"testing"
)

func TestEncryptDecryptConcurrentWithSecureWipe(t *testing.T) {
	dir := t.TempDir()
	keyMu.Lock()
	keyFilePath = ""
	cachedKey = nil
	keyMu.Unlock()
	t.Cleanup(func() {
		keyMu.Lock()
		keyFilePath = ""
		cachedKey = nil
		keyMu.Unlock()
	})

	if err := InitEncryption(dir); err != nil {
		t.Fatalf("InitEncryption failed: %v", err)
	}

	// Verify returned key from loadOrCreateKey is independent of SecureWipe mutation.
	k, err := loadOrCreateKey()
	if err != nil {
		t.Fatalf("loadOrCreateKey failed: %v", err)
	}
	snapshot := append([]byte(nil), k...)

	SecureWipe()

	if !bytes.Equal(k, snapshot) {
		t.Fatalf("SecureWipe mutated a key slice already handed out to caller (use-after-wipe risk)")
	}

	// Concurrent Encrypt/Decrypt + SecureWipe stress check (for -race detector).
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				ct, err := Encrypt([]byte("secret-payload"))
				if err != nil {
					continue
				}
				_, _ = Decrypt(ct)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 25; j++ {
			SecureWipe()
		}
	}()
	wg.Wait()
}

func TestInitEncryptionSwitchesDataDirAndSecureWipeZerosKey(t *testing.T) {
	keyMu.Lock()
	keyFilePath = ""
	cachedKey = nil
	keyMu.Unlock()
	t.Cleanup(func() {
		SecureWipe()
		keyMu.Lock()
		keyFilePath = ""
		cachedKey = nil
		keyMu.Unlock()
	})

	dir1 := t.TempDir()
	dir2 := t.TempDir()

	if err := InitEncryption(dir1); err != nil {
		t.Fatalf("InitEncryption(dir1): %v", err)
	}
	ct1, err := Encrypt([]byte("payload-1"))
	if err != nil {
		t.Fatalf("Encrypt in dir1: %v", err)
	}

	if err := InitEncryption(dir2); err != nil {
		t.Fatalf("InitEncryption(dir2): %v", err)
	}
	// Ciphertext encrypted with dir1's key must NOT decrypt under dir2's key.
	if _, err := Decrypt(ct1); err == nil {
		t.Fatal("InitEncryption(dir2) reused dir1's cached key instead of reinitializing")
	}

	keyMu.RLock()
	backing := cachedKey
	keyMu.RUnlock()
	if len(backing) != 32 {
		t.Fatalf("expected 32-byte cachedKey, got %d", len(backing))
	}

	SecureWipe()

	for i, b := range backing {
		if b != 0 {
			t.Fatalf("SecureWipe did not zero cachedKey byte %d: got %d", i, b)
		}
	}
}
