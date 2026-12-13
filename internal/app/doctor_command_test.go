package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/buildinfo"
)

func TestDoctorPortableIsReadOnlyAndMachineReadable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("UNIVERSAL_CODE_HOME", home)
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"doctor", "portable", "--json"}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var diagnostic buildinfo.Diagnostic
	if err := json.Unmarshal(stdout.Bytes(), &diagnostic); err != nil {
		t.Fatal(err)
	}
	if diagnostic.ProtocolVersion != buildinfo.DiagnosticProtocolVersion ||
		diagnostic.Release.BuildFingerprint == "" ||
		diagnostic.Release.InstallerIncluded || diagnostic.Release.RegistryWrites ||
		diagnostic.Release.AutoUpdateEnabled || !diagnostic.Release.ManualWindows10Matrix {
		t.Fatalf("diagnostic=%#v", diagnostic)
	}
	if _, err := os.Stat(filepath.Join(home, "universal-code.db")); !os.IsNotExist(err) {
		t.Fatalf("doctor created runtime state: %v", err)
	}
	if strings.Contains(stdout.String(), home) {
		t.Fatal("doctor exposed the local home path")
	}
}

func TestDoctorPortableTextIncludesManualMatrixBoundary(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"doctor", "portable"}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 ||
		!strings.Contains(stdout.String(), "windows_10_runtime_matrix: manual") ||
		!strings.Contains(stdout.String(), "fingerprint:") {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}

func TestDoctorSnapshotIsStructuredAndContentFree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("UNIVERSAL_CODE_HOME", home)
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"doctor", "snapshot", "--json"}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var snapshot struct {
		ProtocolVersion string `json:"protocol_version"`
		SchemaVersion   int    `json:"schema_version"`
		Redaction       struct {
			Prompts       string `json:"prompts"`
			TerminalInput string `json:"terminal_input"`
		} `json:"redaction"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.ProtocolVersion != "doctor-snapshot.v1" || snapshot.SchemaVersion == 0 ||
		snapshot.Redaction.Prompts != "withheld" ||
		snapshot.Redaction.TerminalInput != "withheld" ||
		strings.Contains(stdout.String(), home) {
		t.Fatalf("snapshot=%#v output=%s", snapshot, stdout.String())
	}
}

func TestDoctorBrowserNetworkProbeFailsBeforeDiscoveryWithoutExactConfirmation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"doctor", "browser-network-probe", "--product", "edge",
		"--collector", "doctor-test-operator", "--confirm", "yes", "--json"},
		&stdout, &stderr)
	if code == 0 || stdout.Len() != 0 ||
		!strings.Contains(stderr.String(), browserruntime.BrowserNetworkProbeConfirmation) {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestDoctorBrowserReadinessRejectsUnknownProduct(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"doctor", "browser-readiness", "--product", "firefox"},
		&stdout, &stderr)
	if code == 0 || stdout.Len() != 0 ||
		!strings.Contains(stderr.String(), "edge, chrome, or chromium") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}
