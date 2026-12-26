package keelclient

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

// JSON numbers are read as float64. float32 keeps about seven digits, so
// 12345678.91 would become 12345679.
func TestMoneyKeepsItsCents(t *testing.T) {
	for _, amount := range []string{"12345678.91", "0.1", "16777217", "987654321.12"} {
		var item SpendByModelItem
		if err := json.Unmarshal([]byte(`{"model":"m","provider":"p","spend_usd":`+amount+`,"spend_usd_micros":1}`), &item); err != nil {
			t.Fatal(err)
		}
		var limits UsageLimits
		if err := json.Unmarshal([]byte(`{"estimated_cost_ceiling":`+amount+`}`), &limits); err != nil {
			t.Fatal(err)
		}
		for _, v := range []any{item.SpendUsd, *limits.EstimatedCostCeiling} {
			got, err := json.Marshal(v)
			if err != nil || string(got) != amount {
				t.Errorf("%s became %s (%v)", amount, got, err)
			}
		}
	}
}

func TestGeneratedClientHasNoFloat32(t *testing.T) {
	source, err := os.ReadFile("client.gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if found := regexp.MustCompile(`.*\bfloat32\b.*`).FindAll(source, -1); len(found) > 0 {
		t.Fatalf("%d float32 uses, first: %s", len(found), found[0])
	}
}
