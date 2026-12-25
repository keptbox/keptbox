//go:build !darwin

package desktop_test

import "errors"

func hide(string) error {
	return errors.New("only the tests in onwindows, and those on a Mac, have such a mark")
}
