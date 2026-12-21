package usage

import (
	"fmt"
	"sort"
	"strings"
)

// RunsText is `usage runs` as text: one line per run, window share per run over
// runs that ran alone, and output per stage.
func RunsText(ents []RunReport, ledger string) string {
	var sb strings.Builder
	if len(ents) == 0 {
		return fmt.Sprintf("no runs recorded in %s\n", ledger)
	}
	stage := map[string]Totals{}
	var stageOrder []string
	moved := map[string][]float64{}
	fmt.Fprintf(&sb, "%-24s%-22s%6s%6s%9s%10s%6s%6s\n", "item", "recorded", "boxes", "req", "output", "cache rd", "5h", "7d")
	for i := range ents {
		e := &ents[i]
		cols := ""
		shared := len(e.Windows.SharedWith) > 0
		for _, k := range windowNames {
			c := e.Windows.cost(k)
			col := "-"
			if c != nil {
				col = "+" + pct(c.Delta)
				if shared {
					col += "*"
				}
				if !shared {
					moved[k] = append(moved[k], c.Delta)
				}
			}
			cols += fmt.Sprintf("%6s", col)
		}
		rec := e.RecordedAt
		if len(rec) > 19 {
			rec = rec[:19]
		}
		fmt.Fprintf(&sb, "%-24s%-22s%6d%6d%9s%10s%s\n", e.Item, rec, len(e.Boxes), e.Total.Requests,
			FmtK(float64(e.Total.Output)), FmtK(float64(e.Total.CacheRead)), cols)
		keys := make([]string, 0, len(e.ByStage))
		for k := range e.ByStage {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if _, ok := stage[k]; !ok {
				stageOrder = append(stageOrder, k)
			}
			v := stage[k]
			v.Add(e.ByStage[k])
			stage[k] = v
		}
	}
	if len(moved["5h"]) > 0 || len(moved["7d"]) > 0 {
		sb.WriteString("\n* other boxes made requests during that run, so its window share includes theirs\n")
		var parts []string
		for _, k := range windowNames {
			if v := moved[k]; len(v) > 0 {
				sum := 0.0
				for _, x := range v {
					sum += x
				}
				parts = append(parts, fmt.Sprintf("%s mean +%.1f%% over %d", k, sum/float64(len(v))*100, len(v)))
			}
		}
		sb.WriteString("window share per run, over runs that ran alone: " + strings.Join(parts, "; ") + "\n")
	}
	fmt.Fprintf(&sb, "\nby stage, over %d runs (mean output per run that used it):\n", len(ents))
	sort.SliceStable(stageOrder, func(i, j int) bool { return stage[stageOrder[i]].Output > stage[stageOrder[j]].Output })
	for _, k := range stageOrder {
		v := stage[k]
		n := 0
		for i := range ents {
			if _, ok := ents[i].ByStage[k]; ok {
				n++
			}
		}
		fmt.Fprintf(&sb, "  %-26s%9s out  %8s/run  %8s cache rd\n", k, FmtK(float64(v.Output)),
			fmtKFloat(float64(v.Output)/float64(n)), FmtK(float64(v.CacheRead)))
	}
	return sb.String()
}
