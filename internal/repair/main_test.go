package repair

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/testenv"
)

func TestMain(m *testing.M) {
	testenv.RunWithIsolatedUserState(m)
}
