package graphql

// lintProbe is a temporary lint failure for the CI check of the Lint job.
func lintProbe(x int) bool {
	if x != 1 {
		return false
	}
	return true
}

var _ = lintProbe
