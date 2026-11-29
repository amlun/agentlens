package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func updateFixture(t *testing.T) (string, string, ed25519.PrivateKey) {
	t.Helper()
	directory := t.TempDir()
	app := filepath.Join(directory, "AgentLens.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte("<plist>synthetic fixture only</plist>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "MacOS", "AgentLens"), []byte("synthetic executable; no user logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	seed := sha256.Sum256([]byte("sanitized deterministic test-only key; never use in production"))
	private := ed25519.NewKeyFromSeed(seed[:])
	public := base64.StdEncoding.EncodeToString(private.Public().(ed25519.PublicKey))
	writeFixtureArchive(t, directory, private, false)
	return directory, public, private
}

func writeFixtureArchive(t *testing.T, directory string, private ed25519.PrivateKey, omitInfo bool) {
	t.Helper()
	var content strings.Builder
	gz := gzip.NewWriter(&content)
	tarWriter := tar.NewWriter(gz)
	err := filepath.WalkDir(filepath.Join(directory, "AgentLens.app"), func(local string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if omitInfo && entry.Name() == "Info.plist" {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(directory, local)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		if info.IsDir() {
			header.Name += "/"
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(local)
			if err != nil {
				return err
			}
			_, err = tarWriter.Write(data)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	data := []byte(content.String())
	if err := os.WriteFile(filepath.Join(directory, "agentlens-1.2.3-darwin-arm64.tar.gz"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	manifest := updateManifest{
		Version: "1.2.3", URL: "https://github.com/amlun/agentlens/releases/download/v1.2.3/agentlens-1.2.3-darwin-arm64.tar.gz",
		Size: int64(len(data)), Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(private, digest[:])),
	}
	writeManifest(t, directory, manifest)
}

func readManifest(t *testing.T, directory string) updateManifest {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory, "update-darwin-arm64.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest updateManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func writeManifest(t *testing.T, directory string, manifest updateManifest) {
	t.Helper()
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "update-darwin-arm64.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVerifySignedUpdate(t *testing.T) {
	directory, public, _ := updateFixture(t)
	if err := verifyUpdate(directory, "1.2.3", "arm64", public); err != nil {
		t.Fatal(err)
	}
}

func TestRejectInvalidManifest(t *testing.T) {
	for _, name := range []string{"version", "url", "size", "signature", "deltas", "previous"} {
		t.Run(name, func(t *testing.T) {
			directory, public, _ := updateFixture(t)
			manifest := readManifest(t, directory)
			switch name {
			case "version":
				manifest.Version = "9.9.9"
			case "url":
				manifest.URL = "https://example.invalid/unverified.tar.gz"
			case "size":
				manifest.Size++
			case "signature":
				manifest.Signature = base64.StdEncoding.EncodeToString(make([]byte, 64))
			case "deltas":
				manifest.Deltas = []json.RawMessage{json.RawMessage(`{"url":"https://example.invalid"}`)}
			case "previous":
				manifest.Previous = []json.RawMessage{json.RawMessage(`{"version":"0.0.0"}`)}
			}
			writeManifest(t, directory, manifest)
			if err := verifyUpdate(directory, "1.2.3", "arm64", public); err == nil {
				t.Fatal("invalid manifest was accepted")
			}
		})
	}
}

func TestRejectWrongKeyAndTampering(t *testing.T) {
	directory, public, _ := updateFixture(t)
	if err := verifyUpdate(directory, "1.2.3", "arm64", base64.StdEncoding.EncodeToString(make([]byte, 32))); err == nil {
		t.Fatal("wrong key was accepted")
	}
	archive := filepath.Join(directory, "agentlens-1.2.3-darwin-arm64.tar.gz")
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 1
	if err := os.WriteFile(archive, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyUpdate(directory, "1.2.3", "arm64", public); err == nil {
		t.Fatal("tampered archive was accepted")
	}
}

func TestRejectDifferentAndIncompleteBundle(t *testing.T) {
	directory, public, private := updateFixture(t)
	binary := filepath.Join(directory, "AgentLens.app", "Contents", "MacOS", "AgentLens")
	if err := os.WriteFile(binary, []byte("different synthetic executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyUpdate(directory, "1.2.3", "arm64", public); err == nil {
		t.Fatal("different local bundle was accepted")
	}
	writeFixtureArchive(t, directory, private, true)
	if err := verifyUpdate(directory, "1.2.3", "arm64", public); err == nil {
		t.Fatal("incomplete signed bundle was accepted")
	}
}

func TestRejectTraversalMember(t *testing.T) {
	var content strings.Builder
	gz := gzip.NewWriter(&content)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "AgentLens.app/../../outside", Mode: 0o644, Size: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(tw, "fake"); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := verifyArchiveContents(strings.NewReader(content.String()), t.TempDir()); err == nil {
		t.Fatal("path traversal was accepted")
	}
}
