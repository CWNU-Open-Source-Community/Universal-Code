package domain

// SessionGoal belongs to the current chat and workspace across Run turns.
type SessionGoal struct {
	Objective string `json:"objective"`
	Status    string `json:"status"`
	Progress  string `json:"progress,omitempty"`
	Version   int64  `json:"version"`
}

func ValidSessionGoalStatus(status string) bool {
	switch status {
	case "active", "paused", "blocked", "completed", "cancelled":
		return true
	}
	return false
}
