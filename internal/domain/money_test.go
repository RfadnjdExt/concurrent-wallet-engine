package domain

import "testing"

func TestParseAmount(t *testing.T) {
	cases := map[string]bool{
		"1": true, "10000.5000": true, "0.0001": true, "999999999999999.9999": true,
		"": false, "0": false, "-5": false, "0.00001": false, "1e5": false,
		"abc": false, "1.2.3": false, "1000000000000000": false,
	}
	for in, valid := range cases {
		if _, err := ParseAmount(in); (err == nil) != valid {
			t.Errorf("ParseAmount(%q): err=%v, want valid=%v", in, err, valid)
		}
	}
}
