package domain

// SpecialistToolRejection is raised only by input validation, before any
// member of a native batch was recorded or executed. Index is zero-based,
// or -1 for whole-batch failures. Err is private and must not be echoed.
type SpecialistToolRejection struct {
	Index int
	Err   error
}

func (e *SpecialistToolRejection) Error() string { return e.Err.Error() }
func (e *SpecialistToolRejection) Unwrap() error { return e.Err }
