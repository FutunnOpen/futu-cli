package symbol

import "testing"

const eventContract = "KS.KXNFLGAME-26DEC07DALSEA-SEA"

func TestParseEventContract(t *testing.T) {
	tests := []struct {
		input, market, code string
	}{
		{eventContract, "KS", "KXNFLGAME-26DEC07DALSEA-SEA"},
		{"ks.Mixed-Case.1", "KS", "Mixed-Case.1"},
		{"HK.700", "HK", "00700"},
		{"us.aapl", "US", "AAPL"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := Parse(tt.input)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tt.input, err)
			}
			if got.Market != tt.market || got.Code != tt.code || got.FutuCode() != tt.market+"."+tt.code {
				t.Fatalf("Parse(%q) = %+v", tt.input, got)
			}
		})
	}
}
