package postgres

// nullableBytes returns nil for empty byte slices so postgres stores NULL
// rather than an empty value.
func nullableBytes(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

// nullableString returns nil for empty strings so postgres stores NULL.
func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
