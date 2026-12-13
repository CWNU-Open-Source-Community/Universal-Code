package store

import "strings"

// Keep historical fingerprints intact. The old mount is valid only for rows
// copied from v241. New projections must describe the actual runtime mount.
func universalCodeIdentityStatements() []string {
	const previous = "/run/cyberagent/inputs"
	const current = "/run/universal-code/inputs"
	definition := sandboxDockerContainerIOStatements[0]
	if !strings.Contains(definition, "CHECK(mount_target = '"+previous+"')") {
		panic("v242 requires the frozen input projection table from v98")
	}
	definition = strings.Replace(definition, "mount_target = '"+previous+"'", "mount_target IN ('"+previous+"', '"+current+"')", 1)
	statements := []string{
		"ALTER TABLE sandbox_docker_input_projections RENAME TO sandbox_docker_input_projections_v241",
		definition,
		"INSERT INTO sandbox_docker_input_projections SELECT * FROM sandbox_docker_input_projections_v241",
		"DROP TABLE sandbox_docker_input_projections_v241",
		`CREATE TRIGGER universal_code_projection_insert BEFORE INSERT ON sandbox_docker_input_projections
            WHEN NEW.mount_target != '/run/universal-code/inputs'
            BEGIN SELECT RAISE(ABORT, 'invalid input mount'); END`,
		`CREATE TRIGGER universal_code_projection_update BEFORE UPDATE OF mount_target ON sandbox_docker_input_projections
            WHEN NEW.mount_target != OLD.mount_target
            BEGIN SELECT RAISE(ABORT, 'immutable input mount'); END`,
	}

	// Catalog installations are signed. Never rewrite their manifest JSON.
	// Use the v197 guard, which delegates native packages to the component
	// pin check. Reinstalling the earlier v184 guard would reject those packages.
	for _, source := range [][]string{skillCandidatePluginReceiptStatements(), nativeSkillSelectionStatements()} {
		for _, sql := range source {
			if !strings.HasPrefix(sql, "CREATE TRIGGER ") || !strings.Contains(sql, "= 'traverse-skill'") {
				continue
			}
			statements = append(statements, "DROP TRIGGER "+strings.Fields(sql)[2],
				strings.Replace(sql, "= 'traverse-skill'", "IN ('traverse-skill', 'universal-code-skill')", 1))
		}
	}
	if len(statements) != 10 {
		panic("v242 requires the frozen skill import and selection guards")
	}
	// Update only saved route preferences. Historical run/session records,
	// qualification receipts and third-party model names retain their values.
	return append(statements, `UPDATE provider_setting SET value = 'mock/mock-universal-code'
		WHERE key IN ('route.code','route.ctf','route.learn','route.review','route.script')
			AND value = 'mock/mock-cyber-agent'`)
}
