package store

// ts writes UTC RFC3339Nano, whose optional/variable-width fraction makes
// the trailing Z sort a whole second after its fractions (and .1 after .101).
// SQLite's date functions round to milliseconds. Compare the 19-byte second
// prefix followed by exactly nine fraction digits, without changing stored
// timestamps: occurrences also use the original spelling as durable identities.
// expr must be a fixed SQL column or a bind placeholder, never user input.
func sqliteTimeKey(expr string) string {
	return "substr(replace(rtrim(" + expr + ", 'Z'), '.', '') || '000000000', 1, 28)"
}
