package simulation

import (
	"os"
	"strings"
	"testing"

	"github.com/mengelbart/netsim/simulation/internal/media"
	"github.com/stretchr/testify/assert"
)

// writeRecording writes the CSV files of rec to $NETSIM_OUT, or to a
// temporary directory if it is not set, prefixed with the test name.
func writeRecording(t *testing.T, rec *media.Recorder) {
	t.Helper()
	dir := os.Getenv("NETSIM_OUT")
	if dir == "" {
		dir = t.TempDir()
	}
	assert.NoError(t, rec.WriteCSV(dir, strings.ReplaceAll(t.Name(), "/", "_")))
}
