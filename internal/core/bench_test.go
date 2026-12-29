package core

import (
	"fmt"
	"testing"
)

// BenchmarkChanged50k is the comparison decide makes on a large repository
// (S7). The git listing is measured end to end.
func BenchmarkChanged50k(b *testing.B) {
	tree := Tree{}
	for i := range 50000 {
		tree[fmt.Sprintf("d%d/s%d/f%d.go", i%100, i%1000, i)] = Entry{Mode: "100644", Hash: "0123456789abcdef0123456789abcdef01234567", Size: "10"}
	}
	index := newIndex(tree)
	record := Record{}
	for p := range tree {
		record.Inputs = append(record.Inputs, Input{Path: p, Kind: KindContent, State: index.state(Observation{Path: p, Kind: KindContent})})
		if len(record.Inputs) == 5000 {
			break
		}
	}
	record.Inputs = append(record.Inputs, Input{Path: "d1", Kind: KindListing, State: index.state(Observation{Path: "d1", Kind: KindListing})})
	for b.Loop() {
		if changed := Changed(record, tree); len(changed) != 0 {
			b.Fatal(changed[0])
		}
	}
}
