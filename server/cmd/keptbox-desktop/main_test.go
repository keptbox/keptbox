package main

import (
	"os"
	"testing"

	gokeyring "github.com/zalando/go-keyring"
)

// No test here reaches the keyring of whoever runs it: it would leave a session there, or stop at the system's question.
func TestMain(m *testing.M) {
	gokeyring.MockInit()
	os.Exit(m.Run())
}
