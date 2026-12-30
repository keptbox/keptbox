//go:build linux

package drive_test

import (
	"syscall"
	"testing"
)

// The accounts' folders on another file system than the rest, as with files/ on a NAS: a move between the two is a copy and a deletion, and what was
// copied is another file as far as the disk can say. A server that stopped in the middle of a replace took the content of before for nobody's then, and
// cleared it away.
func TestNothingIsLostWithTheFilesOnAnotherFileSystem(t *testing.T) {
	const other = "/dev/shm"
	var here, there syscall.Stat_t
	if syscall.Stat(t.TempDir(), &here) != nil || syscall.Stat(other, &there) != nil || here.Dev == there.Dev {
		t.Skip("no other file system here")
	}
	t.Setenv("KEPT_TEST_FILES", other)
	for name, test := range map[string]func(*testing.T){
		"a replace that never ended":         TestAReplaceThatNeverEndedLosesNothing,
		"another after it":                   TestAReplaceAfterOneThatNeverEndedLosesNothing,
		"a replace stopped halfway":          TestAReplaceThatStoppedHalfwayLosesNothing,
		"of a file not read yet":             TestAReplaceOfAFileNotReadYetThatStoppedHalfway,
		"another version of the same":        TestAnotherVersionOfTheSameContentLosesNothing,
		"what a version needs":               TestPuttingBackTakesNoVersionsContent,
		"taken away outside":                 TestAFileTakenAwayOutsideIsStillForgotten,
		"brought back":                       TestWhatWasBeingBroughtBackIsBroughtBack,
		"a copy of what is in the trash":     TestACopyOfWhatIsInTheTrashIsNew,
		"an account whose files are gone":    TestAnAccountWhoseFilesWereDeletedByHandCanGo,
		"the data folder goes in the middle": TestADataFolderThatGoesBeforeTheCommit,
	} {
		t.Run(name, test)
	}
}
