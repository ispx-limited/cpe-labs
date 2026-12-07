package main

import (
	"os"
	"reflect"
	"testing"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

func TestRegistrationPathsDefaultToTheManifestsObjects(t *testing.T) {
	f, err := os.Open("../../apps/oriel-home.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	m, err := paramtree.LoadAppManifest(f, "oriel-home.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got, err := registrationPaths(m.Tree, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Device.X_ORIEL_Home."}; !reflect.DeepEqual(got, want) {
		t.Fatalf("registrationPaths = %v, want %v", got, want)
	}
	got, _ = registrationPaths(m.Tree, " Device.A., Device.B.,")
	if want := []string{"Device.A.", "Device.B."}; !reflect.DeepEqual(got, want) {
		t.Fatalf("explicit list = %v, want %v", got, want)
	}
}
