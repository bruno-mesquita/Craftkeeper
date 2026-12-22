package domain

import "testing"

func TestValidateSeed(t *testing.T) {
	for _, ok := range []string{"", "-42", "a seed with spaces", "🌱"} {
		if err := ValidateSeed(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"a\nb", "tab\t", `back\slash`, string(make([]byte, 65))} {
		if err := ValidateSeed(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestOpsRoundTrip(t *testing.T) {
	const file = `[
  {
    "uuid": "069a79f4-44e9-4726-a5be-fca90e38aaf5",
    "name": "Notch",
    "level": 4,
    "bypassesPlayerLimit": false
  }
]
`
	ops, err := ParsePlayerList[Operator](OpsFile, file)
	if err != nil || len(ops) != 1 || ops[0].Name != "Notch" || ops[0].Level != 4 {
		t.Fatalf("ops = %+v, %v", ops, err)
	}
	if got := EncodePlayerList(ops); got != file {
		t.Fatalf("encoded = %s", got)
	}
}
