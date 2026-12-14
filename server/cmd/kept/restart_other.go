//go:build !unix

package main

import "errors"

func startAgain() error { return errors.New("the data was moved: start the server again") }
