package tui

import (
	"time"

	"github.com/ekristen/guppi/pkg/state"
)

func ptr(v float64) *float64 { return &v }

// step is a demo history step.
func step(st, who, box, verdict, outcome string, start, end time.Time) state.Step {
	return state.Step{Stage: st, Persona: who, Box: box, Verdict: verdict, Outcome: outcome, Start: start, End: end}
}

// DemoSnapshot is a made-up pipeline with an item in every state, for
// `guppi tui --demo` and the tests: the dashboard without a daemon.
func DemoSnapshot(now time.Time) *state.Snapshot {
	t := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	P, B, N := state.OutcomePassed, state.OutcomeBack, state.OutcomeNow
	return &state.Snapshot{
		Portfolio: "lab", Owner: "lab", Version: "v2.0.0-dev", At: now, PassAt: now.Add(-20 * time.Second), Every: 60,
		Policy: state.Policy{Portfolio: "lab", Mode: "on", MaxRounds: 3},
		Budget: state.Budget{Known: true, FiveHour: ptr(0.33), SevenDay: ptr(0.12), PaceLine: 0.17,
			Launch5h: 0.6, Pause5h: 0.85, Working: 2, Cap: 3},
		Shift: state.Shift{Start: t(300), Merged: 3, Launched: 17, Archived: 15, Moves: 21, Caught: 2, Operator: 1,
			Handed: []string{"lab/aws-nuke#1109"}},
		Done: []state.Item{
			{Ref: "lab/aws-nuke#1095", Repo: "aws-nuke", Number: 1095, Title: "Lambda layer versions are listed twice",
				Status: "status/done", Kind: "closed", Detail: "merged PR #1096", StatusSince: t(35)},
			{Ref: "lab/azure-nuke#88", Repo: "azure-nuke", Number: 88, Title: "Panic on an empty resource group",
				Status: "status/done", Kind: "closed", Detail: "merged PR #89", StatusSince: t(120)},
		},
		Items: []state.Item{
			{Ref: "lab/aws-nuke#1109", Repo: "aws-nuke", Number: 1109, Title: "fix the RDS snapshot paginator",
				Status: "status/merge", IssueOpen: true, Kind: "operator", Waiting: "authorized by the operator, who merges it",
				URL: "https://forge.example.com/lab/aws-nuke/issues/1109", Round: 1, MaxRounds: 3,
				StatusSince: t(25), History: []state.Step{
					step("backlog", "khan", "sbx_k5w6y0k3ka94", "Authorized (policy lab)", P, t(140), t(138)),
					step("implement", "bob", "sbx_p9c0mx0esb2q", "Completion report", P, t(138), t(110)),
					step("review", "garfield", "sbx_tp1n1hywhc22", "Review: BLOCKING (2)", B, t(110), t(101)),
					step("implement", "bob", "sbx_a01mx0esb2q9", "Completion report", P, t(101), t(80)),
					step("review", "garfield", "sbx_wpfwqzhaan1c", "Review: CLEAR", P, t(80), t(70)),
					step("qa", "mulder", "sbx_1mx1q106v43e", "Verification: VERIFIED", P, t(70), t(25)),
					step("merge", "merge-gate", "", "Not auto-merged (policy lab)", N, t(25), time.Time{}),
				}},
			{Ref: "lab/aws-nuke#1108", Repo: "aws-nuke", Number: 1108, Title: "S3 lister skips versioned buckets",
				Status: "status/review", IssueOpen: true, Claimed: true, Kind: "working", Detail: "garfield in sbx_abc",
				Box: "sbx_abc", Persona: "garfield", BoxSince: t(6), MaxRounds: 3, StatusSince: t(6),
				URL: "https://forge.example.com/lab/aws-nuke/issues/1108", History: []state.Step{
					step("repro", "mulder", "sbx_mz2g8gw75xa1", "Reproduction: CONFIRMED", P, t(60), t(52)),
					step("backlog", "khan", "sbx_jvj7x4cynegg", "Authorized (policy lab)", P, t(52), t(50)),
					step("implement", "bob", "sbx_ngy2m5sxk7n2", "Completion report", P, t(50), t(6)),
					step("review", "garfield", "sbx_abc", "", N, t(6), time.Time{}),
				}},
			{Ref: "lab/aws-nuke#989", Repo: "aws-nuke", Number: 989, Title: "Add BedrockImportedModel resource type",
				Status: "status/implement", IssueOpen: true, Claimed: true, Kind: "working", Detail: "bob in sbx_5842",
				Box: "sbx_5842te2zs936", Persona: "bob", BoxSince: t(14), MaxRounds: 3, StatusSince: t(14),
				URL: "https://forge.example.com/lab/aws-nuke/issues/989", History: []state.Step{
					step("triage", "khan", "sbx_0rg7ajyg9a7f", "Triage", P, t(90), t(88)),
					step("idea", "", "", "", P, t(88), t(31)),
					step("requested", "khan", "sbx_g12zzr4c2zep", "Plan", P, t(31), t(30)),
					step("drafted", "", "", "", P, t(30), t(14)),
					step("implement", "bob", "sbx_5842te2zs936", "", N, t(14), time.Time{}),
				}},
			{Ref: "lab/aws-nuke#1100", Repo: "aws-nuke", Number: 1100, Title: "CloudWatch log groups with a retention lock",
				Status: "status/triage", IssueOpen: true, Kind: "gate", Detail: "5h window at 62%", MaxRounds: 3,
				URL:         "https://forge.example.com/lab/aws-nuke/issues/1100",
				StatusSince: t(3), History: []state.Step{step("triage", "khan", "", "", N, t(3), time.Time{})}},
			{Ref: "lab/aws-nuke#1097", Repo: "aws-nuke", Number: 1097, Title: "IAM role tags are read before the role exists",
				Status: "status/qa", IssueOpen: true, Claimed: true, Kind: "stale", Detail: "mulder's box sbx_q7 stopped without a verdict",
				URL:       "https://forge.example.com/lab/aws-nuke/issues/1097",
				MaxRounds: 3, Round: 2, StatusSince: t(48), History: []state.Step{
					step("backlog", "khan", "", "Authorized (policy lab)", P, t(300), t(298)),
					step("implement", "bob", "", "Completion report", P, t(298), t(250)),
					step("review", "garfield", "", "Review: CLEAR", P, t(250), t(240)),
					step("qa", "mulder", "", "Verification: REFUTED", B, t(240), t(230)),
					step("implement", "bob", "", "Completion report", P, t(230), t(200)),
					step("review", "garfield", "", "Review: CLEAR", P, t(200), t(190)),
					step("qa", "mulder", "", "Verification: NOT VERIFIED", B, t(190), t(180)),
					step("implement", "bob", "", "Completion report", P, t(180), t(60)),
					step("review", "garfield", "", "Review: CLEAR", P, t(60), t(48)),
					step("qa", "mulder", "sbx_q7", "", N, t(48), time.Time{}),
				}},
			{Ref: "lab/aws-nuke#1066", Repo: "aws-nuke", Number: 1066, Title: "ECR image scanning findings",
				Status: "status/drafted", IssueOpen: true, Kind: "idle", Detail: "nothing mechanical in status/drafted",
				URL:       "https://forge.example.com/lab/aws-nuke/issues/1066",
				MaxRounds: 3, StatusSince: t(400)},
		},
		Boxes: []state.Box{
			{ID: "sbx_5842te2zs936", Persona: "bob", Stage: "implement", Item: "lab/aws-nuke#989",
				Created: t(14), State: "running", Agent: "working", Working: true},
			{ID: "sbx_abc", Persona: "garfield", Stage: "review", Item: "lab/aws-nuke#1108",
				Created: t(6), State: "running", Agent: "working", Working: true},
			{ID: "sbx_q7", Persona: "mulder", Stage: "qa", Item: "lab/aws-nuke#1097",
				Created: t(48), State: "stopped", Agent: "exited"},
		},
		Events: []state.Event{
			{At: t(14), Ref: "lab/aws-nuke#989", Kind: "launched", Text: "lab/aws-nuke#989: launched: bob for status/implement in sbx_5842te2zs936"},
			{At: t(6), Ref: "lab/aws-nuke#1108", Kind: "moved", Text: "lab/aws-nuke#1108: moved: status/implement -> status/review"},
			{At: t(6), Ref: "lab/aws-nuke#1108", Kind: "launched", Text: "lab/aws-nuke#1108: launched: garfield for status/review in sbx_abc"},
			{At: t(3), Ref: "lab/aws-nuke#1100", Kind: "gate", Text: "lab/aws-nuke#1100: gate: 5h window at 62%"},
			{At: t(1), Ref: "lab/aws-nuke#1109", Kind: "operator", Text: "lab/aws-nuke#1109: operator: authorized by the operator, who merges it"},
		},
	}
}
