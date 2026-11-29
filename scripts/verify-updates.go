// verify-updates checks MyGo 0.10's Ed25519 signature over the archive SHA-256.
// It deliberately uses only the Go standard library and never accesses the network.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type updateManifest struct {
	Version   string            `json:"version"`
	URL       string            `json:"url"`
	Size      int64             `json:"size"`
	Signature string            `json:"signature"`
	Deltas    []json.RawMessage `json:"deltas"`
	Previous  []json.RawMessage `json:"previous"`
}

func verifyUpdate(directory, version, arch, publicKey string) error {
	if arch != "arm64" && arch != "amd64" && arch != "universal" {
		return errors.New("unsupported update architecture")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKey))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("invalid Ed25519 public key")
	}
	name := "agentlens-" + version + "-darwin-" + arch + ".tar.gz"
	manifestData, err := os.ReadFile(filepath.Join(directory, "update-darwin-"+arch+".json"))
	if err != nil {
		return err
	}
	if len(manifestData) > 1<<20 {
		return errors.New("update manifest exceeds MyGo size limit")
	}
	var manifest updateManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return err
	}
	wantURL := "https://github.com/amlun/agentlens/releases/download/v" + version + "/" + name
	if manifest.Version != version || manifest.URL != wantURL {
		return errors.New("manifest version or archive URL does not match the release")
	}
	// Config deliberately disables deltas: all published references must be local,
	// verified assets, not stale previous releases or unverified external downloads.
	if len(manifest.Deltas) != 0 || len(manifest.Previous) != 0 {
		return errors.New("expected updates.deltas=0 with no previous archive references")
	}
	archive, err := os.Open(filepath.Join(directory, name))
	if err != nil {
		return err
	}
	defer archive.Close()
	stat, err := archive.Stat()
	if err != nil {
		return err
	}
	if !stat.Mode().IsRegular() || manifest.Size <= 0 || manifest.Size > 1<<30 || stat.Size() != manifest.Size {
		return errors.New("update archive size does not match its manifest")
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, archive); err != nil {
		return err
	}
	signature, err := base64.StdEncoding.DecodeString(manifest.Signature)
	if err != nil || !ed25519.Verify(key, digest.Sum(nil), signature) {
		return errors.New("update archive Ed25519 signature verification failed")
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return verifyArchiveContents(archive, directory)
}

func verifyArchiveContents(reader io.Reader, directory string) error {
	gz, err := gzip.NewReader(reader)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(header.Name, "/")
		if !fs.ValidPath(name) || path.Clean(name) != name || strings.Contains(name, "\\") ||
			(name != "AgentLens.app" && !strings.HasPrefix(name, "AgentLens.app/")) || seen[name] {
			return fmt.Errorf("unsafe or duplicate update archive member: %q", header.Name)
		}
		seen[name] = true
		local := filepath.Join(directory, filepath.FromSlash(name))
		info, err := os.Lstat(local)
		if err != nil {
			return err
		}
		if fs.FileMode(header.Mode).Perm() != info.Mode().Perm() {
			return fmt.Errorf("update member permissions differ: %s", name)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if !info.IsDir() {
				return fmt.Errorf("update member is not a directory: %s", name)
			}
		case tar.TypeSymlink:
			link, err := os.Readlink(local)
			if err != nil || link != header.Linkname || path.IsAbs(link) {
				return fmt.Errorf("update symlink differs or is absolute: %s", name)
			}
			target := path.Clean(path.Join(path.Dir(name), link))
			if target != "AgentLens.app" && !strings.HasPrefix(target, "AgentLens.app/") {
				return fmt.Errorf("update symlink escapes app: %s", name)
			}
		case tar.TypeReg:
			if !info.Mode().IsRegular() || header.Size != info.Size() {
				return fmt.Errorf("update file size or type differs: %s", name)
			}
			localFile, err := os.Open(local)
			if err != nil {
				return err
			}
			localHash, archiveHash := sha256.New(), sha256.New()
			_, localErr := io.Copy(localHash, localFile)
			closeErr := localFile.Close()
			_, archiveErr := io.Copy(archiveHash, tr)
			if localErr != nil || closeErr != nil || archiveErr != nil || !equalDigest(localHash.Sum(nil), archiveHash.Sum(nil)) {
				return fmt.Errorf("update file content differs: %s", name)
			}
		default:
			return fmt.Errorf("unsupported update archive member: %s", name)
		}
	}
	if !seen["AgentLens.app/Contents/Info.plist"] {
		return errors.New("update archive is missing the app Info.plist")
	}
	return filepath.WalkDir(filepath.Join(directory, "AgentLens.app"), func(local string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(directory, local)
		if err != nil {
			return err
		}
		if !seen[filepath.ToSlash(rel)] {
			return fmt.Errorf("update archive is missing bundle member: %s", rel)
		}
		return nil
	})
}

func equalDigest(a, b []byte) bool {
	return string(a) == string(b)
}

func main() {
	directory := flag.String("directory", "", "MyGo platform output directory")
	version := flag.String("version", "", "release version without v")
	arch := flag.String("arch", "", "arm64 or amd64")
	publicKey := flag.String("public-key", "", "base64 Ed25519 public key")
	flag.Parse()
	if *directory == "" || *version == "" || *arch == "" || *publicKey == "" {
		fmt.Fprintln(os.Stderr, "directory, version, arch and public-key are required")
		os.Exit(1)
	}
	if err := verifyUpdate(*directory, *version, *arch, *publicKey); err != nil {
		fmt.Fprintln(os.Stderr, "Update verification failed:", err)
		os.Exit(1)
	}
	fmt.Println("Verified signed update and complete bundle for darwin-" + *arch)
}
