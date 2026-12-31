package main

import (
	"os"
	"testing"
)

// Needs a person, so it runs only in the double-click test.
func TestHelloWindows(t *testing.T) {
	if os.Getenv("WIFIHOLE_ASK") == "" {
		t.Skip("nobody to ask")
	}
	switch prove("Wifihole is testing Windows Hello") {
	case proofYes:
		t.Log("Windows Hello: works")
	case proofImpossible:
		t.Log("Windows Hello: NOT set up on this PC, so NOT TESTED")
	default:
		t.Error("Windows Hello: refused or closed")
	}
}
