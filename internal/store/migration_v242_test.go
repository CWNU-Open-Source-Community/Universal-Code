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
