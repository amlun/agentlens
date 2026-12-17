package attention

import (
	"os"
	"testing"

	"github.com/amlun/agentlens/internal/i18n"
)

func TestMain(m *testing.M) {
	i18n.Set(i18n.Chinese)
	os.Exit(m.Run())
}
