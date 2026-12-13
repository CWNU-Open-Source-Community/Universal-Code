package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/sandbox"
)

func TestSchemaV242PreservesInputEvidenceAndRetiresOldMount(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "mounts.db")
	st, run, root := openSandboxManifestStoreAt(t, ctx, path, 241)
	plan, spec, observation := newDockerContainerIOStoreAuthority(t, ctx, st, run.ID, root, "mount-upgrade")
	const old = "/run/cyberagent/inputs"
	insert := func(key, target string) error {
		_, err := st.db.ExecContext(ctx, insertDockerInputProjectionSQL, key, "attempt-"+key, 1, plan.ID,
			observation.ID, run.ID, observation.MissionID, observation.WorkspaceID,
			"sandbox_docker_input_projection.v1", observation.InputArtifactDigest,
			spec.SpecFingerprint, spec.AuthorityFingerprint, target, 1, 4, storeTestDigest(key), ts(time.Now().UTC()))
		return err
	}
	if err := insert("before", old); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var target, digest string
	if err := st.db.QueryRowContext(ctx, "SELECT mount_target,projection_fingerprint FROM sandbox_docker_input_projections WHERE id='before'").Scan(&target, &digest); err != nil || target != old || digest != storeTestDigest("before") {
		t.Fatalf("changed historical projection: %q %q %v", target, digest, err)
	}
	if err := insert("retired", old); err == nil || !strings.Contains(err.Error(), "invalid input mount") {
		t.Fatalf("retired mount: %v", err)
	}
	if err := insert("current", sandbox.DockerInputArtifactMountTarget); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, "UPDATE sandbox_docker_input_projections SET mount_target=? WHERE id='before'", sandbox.DockerInputArtifactMountTarget); err == nil {
		t.Fatal("rewrote the signed mount of an existing projection")
	}
}

func TestSchemaV242MovesOnlyBuiltInMockRoutes(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "routes.db")
	st := openHistoricalTestDatabase(t, path, 241)
	const old = "mock/mock-cyber-agent"
	values := map[string]string{
		"route.review": old, "route.code": old, "route.ctf": old,
		"route.script": "mock/mock-code", "route.learn": "custom/mock-cyber-agent",
		"other.setting": old,
	}
	for key, value := range values {
		if err := st.SetProviderSetting(ctx, key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	for key, want := range values {
		switch key {
		case "route.code", "route.ctf", "route.review":
			want = "mock/mock-universal-code"
		}
		got, found, err := next.GetProviderSetting(ctx, key)
		if err != nil || !found || got != want {
			t.Errorf("%s = %q, want %q (found=%v, err=%v)", key, got, want, found, err)
		}
	}
}
