package paramtree

import (
	"math/rand" //nolint:gosec
	"strings"
	"testing"
)

func loadHostNames(t *testing.T, block string) (*HostNames, error) {
	t.Helper()
	prof, err := LoadProfileFromReader(strings.NewReader("parameters:\n  - path: Device.X\n    type: xsd:string\n    value: x\n"+block), "test.yaml")
	if err != nil {
		return nil, err
	}
	return prof.Fleet.HostNames, nil
}

func TestHostNamesFollowTheirPatternsAndWeights(t *testing.T) {
	h, err := loadHostNames(t, `
hostNames:
  lists:
    first: [Ada]
  kinds:
    phone:
      - { pattern: "{first}s-Phone-{HEX:4}", weight: 3 }
      - "Phone-{num:7-7}-{alnum:2}"
`)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	rng := rand.New(rand.NewSource(1))
	for range 4000 {
		name, err := h.Name("phone", rng)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case len(name) == 15 && strings.HasPrefix(name, "Adas-Phone-") && strings.ToUpper(name[11:]) == name[11:]:
			counts["first"]++
		case len(name) == 10 && strings.HasPrefix(name, "Phone-7-"):
			counts["second"]++
		default:
			t.Fatalf("name %q matches no pattern", name)
		}
	}
	if share := float64(counts["first"]) / 4000; share < 0.7 || share > 0.8 {
		t.Errorf("weight 3 of 4 drew %.2f of the names", share)
	}
	if _, err := h.Name("toaster", rng); err == nil || !strings.Contains(err.Error(), "phone") {
		t.Errorf("an unknown kind: %v, want an error naming the kinds there are", err)
	}
}

func TestHostNamesRefuseWhatTheyCannotDraw(t *testing.T) {
	for name, block := range map[string]string{
		"unknown list":     "hostNames:\n  kinds:\n    phone: [\"{nope}\"]\n",
		"unknown form":     "hostNames:\n  kinds:\n    phone: [\"{oct:3}\"]\n",
		"bad length":       "hostNames:\n  kinds:\n    phone: [\"{hex:0}\"]\n",
		"bad range":        "hostNames:\n  kinds:\n    phone: [\"{num:9-1}\"]\n",
		"unclosed":         "hostNames:\n  kinds:\n    phone: [\"{hex:2\"]\n",
		"empty list":       "hostNames:\n  lists:\n    first: []\n  kinds:\n    phone: [x]\n",
		"no kinds":         "hostNames:\n  lists:\n    first: [a]\n",
		"dotted kind":      "hostNames:\n  kinds:\n    phone.1: [x]\n",
		"negative weight":  "hostNames:\n  kinds:\n    phone:\n      - { pattern: x, weight: -1 }\n",
		"kind no patterns": "hostNames:\n  kinds:\n    phone: []\n",
	} {
		if _, err := loadHostNames(t, block); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}
