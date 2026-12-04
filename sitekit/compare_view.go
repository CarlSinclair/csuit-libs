package sitekit

import "fmt"

type CompareRow struct {
	Label string
	Us    string
	Cells []string
}

type CompareTable struct {
	Title       string
	Us          string
	Competitors []string
	Rows        []CompareRow
}

func (v *View) Compare(fallbackTitle string) *CompareTable {
	if v == nil {
		return nil
	}
	const maxRows, maxComp = 8, 4
	var names []int
	t := &CompareTable{Title: v.Text("compare", "title", fallbackTitle), Us: v.Text("compare", "us", "")}
	for c := 1; c <= maxComp; c++ {
		if n := v.Text("compare", fmt.Sprintf("competitor%d", c), ""); n != "" {
			names = append(names, c)
			t.Competitors = append(t.Competitors, n)
		}
	}
	for r := 1; r <= maxRows; r++ {
		label := v.Text("compare", fmt.Sprintf("row%d_label", r), "")
		if label == "" {
			continue
		}
		row := CompareRow{Label: label, Us: v.Text("compare", fmt.Sprintf("row%d_us", r), "")}
		for _, c := range names {
			row.Cells = append(row.Cells, v.Text("compare", fmt.Sprintf("row%d_c%d", r, c), ""))
		}
		t.Rows = append(t.Rows, row)
	}
	if len(t.Rows) == 0 || len(t.Competitors) == 0 {
		return nil
	}
	return t
}
