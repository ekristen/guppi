package dispatch

import (
	"github.com/ekristen/guppi/pkg/portfolio"
)

// The lab's roster, as its portfolio has it: the tests' fixtures are written
// against these accounts.
const (
	Dev    = "bob"
	Review = "garfield"
	QA     = "mulder"
	PM     = "khan"
	Merge  = "merge-gate"
	Guppi  = "guppi"
	Bill   = "bill"
	Howard = "howard"
)

// labPortfolio is portfolios/lab.yaml, without reading it.
func labPortfolio() *portfolio.Portfolio {
	no := false
	return portfolio.New(portfolio.Portfolio{
		Name: "lab", Forge: "myforge", Owner: "lab", Inbox: "ops",
		Dispatcher: Guppi,
		Stages: map[string]portfolio.Stage{
			"pm": {Persona: PM, Role: "forgejo-lab-pm"}, "research": {Persona: Bill, Checkout: &no},
			"repro": {Persona: QA}, "implement": {Persona: Dev}, "review": {Persona: Review},
			"qa": {Persona: QA}, "merge": {Persona: Merge, Checkout: &no},
		},
		Accounts: map[string]string{Dev: Dev, Review: Review, QA: QA, PM: PM, Merge: Merge, Bill: Bill,
			Howard: Howard},
	}, "forgejo", "forge.example.com", "https://forge.example.com/api/v1")
}
