package uiweb

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"path"
	"strings"
	"testing"
)

// assetsDirectory is the embedded directory every vendored file sits in.
const assetsDirectory = "assets"

// gzipSuffix ends the name of a file stored compressed with gzip -9n.
const gzipSuffix = ".gz"

// maxEmbeddedBytes bounds the stored size of all embedded files together.
const maxEmbeddedBytes = 512 << 10

// vendoredFile is one file line of VENDOR.txt.
type vendoredFile struct {
	name         string
	upstreamPath string
	sha256       string
}

// vendorManifest is what VENDOR.txt records: each package's version and each vendored file.
type vendorManifest struct {
	versions map[string]string
	files    []vendoredFile
}

// readVendorManifest parses the embedded VENDOR.txt, failing the test on a line it cannot read.
func readVendorManifest(t *testing.T) vendorManifest {
	t.Helper()
	content, err := assets.ReadFile(vendorManifestFile)
	if err != nil {
		t.Fatalf("read %s: %v", vendorManifestFile, err)
	}
	manifest := vendorManifest{versions: map[string]string{}}
	currentPackage := ""
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for lineNumber := 1; scanner.Scan(); lineNumber++ {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, ": ")
		if !found {
			t.Fatalf("%s:%d: no \"key: value\" in %q", vendorManifestFile, lineNumber, line)
		}
		switch key {
		case "package":
			currentPackage = value
		case "version":
			manifest.versions[currentPackage] = value
		case "file":
			manifest.files = append(manifest.files, parseFileLine(t, lineNumber, value))
		}
	}
	return manifest
}

// parseFileLine reads the value of a file line: <name> <- <upstream path> sha256 <hex>.
func parseFileLine(t *testing.T, lineNumber int, value string) vendoredFile {
	t.Helper()
	fields := strings.Fields(value)
	if len(fields) != 5 || fields[1] != "<-" || fields[3] != "sha256" {
		t.Fatalf("%s:%d: file line %q is not \"<name> <- <upstream path> sha256 <hex>\"", vendorManifestFile, lineNumber, value)
	}
	return vendoredFile{name: fields[0], upstreamPath: fields[2], sha256: fields[4]}
}

// upstreamBytes returns the upstream bytes of the embedded file at name: as stored, or
// uncompressed for a .gz file, whose gzip header must carry no name and no time (gzip -n).
func upstreamBytes(t *testing.T, name string) []byte {
	t.Helper()
	stored, err := assets.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if !strings.HasSuffix(name, gzipSuffix) {
		return stored
	}
	reader, err := gzip.NewReader(bytes.NewReader(stored))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if reader.Name != "" || !reader.ModTime.IsZero() {
		t.Errorf("%s: gzip header carries name %q and time %v; want neither (gzip -9n)", name, reader.Name, reader.ModTime)
	}
	uncompressed, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return uncompressed
}

// embeddedFileNames lists the paths of every embedded file.
func embeddedFileNames(t *testing.T) []string {
	t.Helper()
	entries, err := fs.ReadDir(assets, assetsDirectory)
	if err != nil {
		t.Fatalf("read %s: %v", assetsDirectory, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, path.Join(assetsDirectory, entry.Name()))
	}
	return names
}

func TestAssets_MatchVendorManifest(t *testing.T) {
	manifest := readVendorManifest(t)

	for _, file := range manifest.files {
		t.Run(file.name, func(t *testing.T) {
			name := path.Join(assetsDirectory, file.name)
			sum := sha256.Sum256(upstreamBytes(t, name))

			if got := hex.EncodeToString(sum[:]); got != file.sha256 {
				t.Errorf("%s: sha256 %s; %s records %s for %s", name, got, vendorManifestFile, file.sha256, file.upstreamPath)
			}
		})
	}
}

func TestAssets_EveryFileInVendorManifest(t *testing.T) {
	listed := map[string]bool{vendorManifestFile: true}
	for _, file := range readVendorManifest(t).files {
		listed[path.Join(assetsDirectory, file.name)] = true
	}

	embedded := embeddedFileNames(t)

	for _, name := range embedded {
		if !listed[name] {
			t.Errorf("%s is embedded but %s has no file line for it", name, vendorManifestFile)
		}
	}
	for _, name := range []string{xtermScriptFile, fitAddonScriptFile, xtermStylesheetFile, xtermLicenceFile, fitAddonLicenceFile} {
		if !listed[name] {
			t.Errorf("%s has no file line for %s", vendorManifestFile, name)
		}
	}
	if len(embedded) != len(listed) {
		t.Errorf("%s embeds %d files; %s accounts for %d", assetsDirectory, len(embedded), vendorManifestFile, len(listed))
	}
}

func TestVendorManifest_Versions(t *testing.T) {
	want := map[string]string{"@xterm/xterm": "6.0.0", "@xterm/addon-fit": "0.11.0"}

	versions := readVendorManifest(t).versions

	for pkg, version := range want {
		if versions[pkg] != version {
			t.Errorf("%s names %s version %q; want %q", vendorManifestFile, pkg, versions[pkg], version)
		}
	}
}

func TestAssets_LicencesGrantMITPermission(t *testing.T) {
	const permissionGrant = "Permission is hereby granted, free of charge"
	const copyrightPrefix = "Copyright (c)"

	for _, name := range []string{xtermLicenceFile, fitAddonLicenceFile} {
		t.Run(name, func(t *testing.T) {
			content, err := assets.ReadFile(name)
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			text := string(content)

			if !strings.Contains(text, permissionGrant) {
				t.Errorf("%s does not hold %q", name, permissionGrant)
			}
			if !hasLinePrefix(text, copyrightPrefix) {
				t.Errorf("%s has no line starting %q", name, copyrightPrefix)
			}
		})
	}
}

// hasLinePrefix reports whether a line of text starts with prefix.
func hasLinePrefix(text, prefix string) bool {
	for line := range strings.Lines(text) {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func TestAssets_TotalSize(t *testing.T) {
	total := 0
	for _, name := range embeddedFileNames(t) {
		content, err := assets.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		total += len(content)
	}

	if total > maxEmbeddedBytes {
		t.Errorf("%s embeds %d bytes; at most %d", assetsDirectory, total, maxEmbeddedBytes)
	}
}
