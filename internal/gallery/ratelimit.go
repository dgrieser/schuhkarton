package gallery

import (
	"crypto/sha256"
	"sync"
	"time"

	"github.com/mittwald/cli-kit/ai"
)

// rateWindow is how long the service counts requests; rateKeep is how many
// of them are left for other programs on the account.
var (
	rateWindow = 61 * time.Second

	rateUnknown = 20 * time.Second // the wait after a 429 when the window is not known
	rateRetries = 5                // 429 for the same request: then the job pauses
)

var budgets sync.Map // URL + key -> *ai.Quota

func budgetFor(url, key string) *ai.Quota {
	b, _ := budgets.LoadOrStore(sha256.Sum256([]byte(url+"\x00"+key)), &ai.Quota{Window: rateWindow, UnknownWait: rateUnknown})
	return b.(*ai.Quota)
}
