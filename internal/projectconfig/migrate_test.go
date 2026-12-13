package projectconfig

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspaceidentity"
)

func TestMigrateDirectoryPreservesNarrowingAndInstructions(t *testing.T) {
	root := t.TempDir()
	writeConfig(t, root, "protocol: project_config.v1\nread_only: true\n")
	if err := os.WriteFile(filepath.Join(root, ConfigDirName, "instructions.md"), []byte("Keep private files out of commits."), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, ConfigDirName), filepath.Join(root, previousConfigDir)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadWorkspace(t.Context(), root); err == nil || !strings.Contains(err.Error(), "project-config migrate") {
		t.Fatalf("old restrictions silently ignored: %v", err)
	}
	if _, err := DiscoverInstructions(t.Context(), root, "."); err == nil {
		t.Fatal("old instructions silently ignored")
	}
	if moved, err := MigrateDirectory(t.Context(), root); err != nil || !moved {
		t.Fatalf("migrate: %t %v", moved, err)
	}
	c, found, err := LoadWorkspace(t.Context(), root)
	if err != nil || !found || c.ReadOnly == nil || !*c.ReadOnly {
		t.Fatalf("lost restriction: %v", err)
	}
	if got, err := DiscoverInstructions(t.Context(), root, "."); err != nil || len(got.Sources) != 1 {
		t.Fatalf("lost instructions: %v", err)
	}
	if moved, err := MigrateDirectory(t.Context(), root); moved || err != nil {
		t.Fatalf("repeat: %t %v", moved, err)
	}
}
func TestMigrateDirectoryRejectsConflictsAndLinks(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, previousConfigDir)
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, root, "protocol: project_config.v1\n")
	if moved, err := MigrateDirectory(t.Context(), root); moved || err == nil {
		t.Fatal("merged conflicting settings")
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	if err := os.Symlink(old, filepath.Join(elsewhere, previousConfigDir)); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if moved, err := MigrateDirectory(t.Context(), elsewhere); moved || err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestMigrationPreservesRootNestedAndPinnedExclusions(t *testing.T) {
	root := t.TempDir()
	ctx := t.Context()
	const config = "# keep my formatting\nprotocol: project_config.v1\nexclude_paths: ['.prayu/private', 'pkg/.prayu/secrets/**', '**/.pr[ae]yu/hide', '.universal-code/new']\n"
	const ignore = "# local only\r\n.prayu/instructions.md\r\npkg/.pr*yu/rules/private-*.md\r\n.prayu/rules/.universal-code/hidden.md\r\n.prayu[/]rules/local.md\r\n"
	writeInstruction(t, root, previousConfigDir+"/config.yaml", config)
	writeInstruction(t, root, previousConfigDir+"/instructions.ignore", ignore)
	writeInstruction(t, root, previousConfigDir+"/instructions.md", "private root")
	writeInstruction(t, root, previousConfigDir+"/rules/local.md", "private local")
	writeInstruction(t, root, previousConfigDir+"/rules/"+ConfigDirName+"/hidden.md", "private subtree")
	writeInstruction(t, root, "pkg/"+previousConfigDir+"/rules/private-only.md", "private nested")
	writeInstruction(t, root, "pkg/"+previousConfigDir+"/rules/public.md", "public")
	for _, dir := range []string{root, filepath.Join(root, "pkg")} {
		if ok, err := MigrateDirectory(ctx, dir); err != nil || !ok {
			t.Fatalf("migrate: %v %v", ok, err)
		}
	}
	for file, want := range map[string]string{ConfigFileName: config, InstructionIgnoreFile: ignore} {
		if got, err := os.ReadFile(filepath.Join(root, ConfigDirName, file)); err != nil || string(got) != want {
			t.Fatalf("%s was rewritten: %v", file, err)
		}
	}
	cfg, found, err := LoadWorkspace(ctx, root)
	if err != nil || !found {
		t.Fatalf("load migrated configuration: %v", err)
	}
	policy := workspaceidentity.PathPolicy{ExcludePaths: cfg.ExcludePaths}
	for _, path := range []string{".universal-code/private/notes.txt", "pkg/.universal-code/secrets/file",
		"pkg/.universal-code/hide", ".universal-code/new", ".prayu/private/notes.txt"} {
		if err := policy.Check(path); err == nil {
			t.Errorf("lost exclusion for %s", path)
		}
	}
	for _, path := range []string{".universal-code/public", ".universal-code-copy/private", "pkg/other/secrets/file"} {
		if err := policy.Check(path); err != nil {
			t.Errorf("unrelated %s was excluded: %v", path, err)
		}
	}
	if workspaceidentity.MatchPath(".prayu/private", ".universal-code/private") {
		t.Fatal("a normal search glob must not acquire an alias")
	}
	snapshot, err := DiscoverInstructions(ctx, root, "pkg")
	if err != nil || len(snapshot.Sources) != 1 || snapshot.Sources[0].Path != "pkg/.universal-code/rules/public.md" {
		t.Fatalf("expected only public guidance, got %d sources: %v", len(snapshot.Sources), err)
	}

	// A successor run can still use the snapshot pinned before migration.
	old := Effective{Protocol: ProtocolVersion, ExcludePaths: []string{"**/.prayu/private"}}
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := PathPolicy(domain.RunConfig{ProjectConfig: raw, ProjectConfigFingerprint: old.Fingerprint()})
	if err != nil || pinned.Check("pkg/.universal-code/private/notes.txt") == nil {
		t.Fatalf("pinned denial lost: %v", err)
	}
}

func TestMigrationKeepsIgnoreAcrossMultipleRenamedDirectories(t *testing.T) {
	root := t.TempDir()
	const rules = ".prayu/rules/.prayu/rules/private.md" + "\n" +
		".prayu[/]rules/.universal-code/rules/.pr*yu/rules/mixed.md" + "\n"
	writeInstruction(t, root, ".prayu/instructions.ignore", rules)
	writeInstruction(t, root, ".prayu/rules/.prayu/rules/private.md", "private")
	writeInstruction(t, root, ".prayu/rules/.prayu/rules/.prayu/rules/mixed.md", "mixed")
	writeInstruction(t, root, ".prayu/rules/.prayu/rules/public.md", "public")
	for _, dir := range []string{".", ".universal-code/rules", ".universal-code/rules/.universal-code/rules"} {
		if ok, err := MigrateDirectory(t.Context(), filepath.Join(root, dir)); err != nil || !ok {
			t.Fatalf("migrate %s: %v", dir, err)
		}
	}
	snapshot, err := DiscoverInstructions(t.Context(), root, ".")
	if err != nil || len(snapshot.Sources) != 1 || snapshot.Sources[0].Path != ".universal-code/rules/.universal-code/rules/public.md" {
		t.Fatalf("expected only public guidance, got %d sources: %v", len(snapshot.Sources), err)
	}
}

func TestMigratedInstructionPatternsMatchOriginalPaths(t *testing.T) {
	const filename = "目录/.universal-code/rules/.universal-code/notes.md"
	for _, pattern := range []string{
		"??/.prayu/rules/.prayu/*.md",
		"目*/.pr[ae]yu[/]r*es/[.]universal-*/notes.md",
		"目录/.universal-code/rules/.p**?yu/n*.md",
		"目录/.prayu[^x]rules/.universal-code/notes.md",
		"目录/.prayu[/x]rules/.prayu/notes.md",
		"目录/.*[p/]*ules/.prayu/notes.md",
		"目录/.*[p/]r*les/.prayu/notes.md",
		"目录/.prayu/rules/.universal-cod*[^x]*notes.md",
		"目录/.prayu?rules/.prayu/notes.md",
		"目录/.prayu*rules/.prayu/notes.md",
		"目录/.prayu/rules/.prayu-copy/notes.md",
		"目录/[.prayu/rules/.prayu/notes.md",
		"目录/.prayu/rules/.prayu/private.md",
	} {
		var want bool
		for _, first := range []string{ConfigDirName, previousConfigDir} {
			for _, second := range []string{ConfigDirName, previousConfigDir} {
				matched, _ := path.Match(pattern, path.Join("目录", first, "rules", second, "notes.md"))
				want = want || matched
			}
		}
		if got := matchesMigratedInstruction(pattern, filename); got != want {
			t.Errorf("pattern %q matched=%v want=%v", pattern, got, want)
		}
	}
}

func BenchmarkMigratedInstructionIgnore(b *testing.B) {
	patterns := []string{strings.Repeat("[x/]", (MaxInstructionIgnoreBytes-4)/4) + "z.md"}
	for b.Loop() {
		if ignoredInstructionPath(".universal-code/rules/t.md", patterns) {
			b.Fatal("unrelated rule matched")
		}
	}
}
