package simulation

import (
	"os"
	"strings"
	"testing"
)

// congestionControllers returns the QUIC congestion controllers listed in
// $NETSIM_CC (comma separated), or reno if it is not set.
func congestionControllers(t *testing.T) []string {
	t.Helper()
	v := os.Getenv("NETSIM_CC")
	if v == "" {
		return []string{"reno"}
	}
	return strings.Split(v, ",")
}
