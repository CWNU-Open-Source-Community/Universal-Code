package store

import "regexp"

// These patterns describe the historical migration statements, not arbitrary SQL.
var (
	createMigrationTrigger = regexp.MustCompile(`(?is)^\s*CREATE TRIGGER\s+(?:IF NOT EXISTS\s+)?(\w+)`)
	dropMigrationTrigger   = regexp.MustCompile(`(?is)^\s*DROP TRIGGER\s+(?:IF EXISTS\s+)?(\w+)`)
	dropMigrationTable     = regexp.MustCompile(`(?is)^\s*DROP TABLE\s+(?:IF EXISTS\s+)?(\w+)`)
	migrationTriggerTable  = regexp.MustCompile(`(?i)\bON\s+(\w+)`)
)

type migrationTrigger struct {
	statement string
	table     string
}

// liveMigrationTriggers tracks the triggers still in effect after a fixed
// migration prefix. SQLite drops a table's own triggers automatically.
// Index each definition once instead of reparsing every trigger on each DROP.
func liveMigrationTriggers(previous []migration) map[string]migrationTrigger {
	triggers := make(map[string]migrationTrigger)
	byTable := make(map[string][]string)
	for _, step := range previous {
		for _, statement := range step.Statements {
			if match := createMigrationTrigger.FindStringSubmatch(statement); len(match) == 2 {
				name := match[1]
				trigger := migrationTrigger{statement: statement}
				if binding := migrationTriggerTable.FindStringSubmatch(statement); len(binding) == 2 {
					trigger.table = binding[1]
					byTable[trigger.table] = append(byTable[trigger.table], name)
				}
				triggers[name] = trigger
			} else if match := dropMigrationTrigger.FindStringSubmatch(statement); len(match) == 2 {
				delete(triggers, match[1])
			} else if match := dropMigrationTable.FindStringSubmatch(statement); len(match) == 2 {
				table := match[1]
				for _, name := range byTable[table] {
					// A dropped name may since have been reused on another table.
					if triggers[name].table == table {
						delete(triggers, name)
					}
				}
				delete(byTable, table)
			}
		}
	}
	return triggers
}
