package activitylog

import (
	"os"
	"testing"

	"github.com/jagottsicher/breakthrough/internal/testhome"
)

// TestMain keeps this package's tests out of the real home directory.
func TestMain(m *testing.M) { os.Exit(testhome.Main(m)) }
