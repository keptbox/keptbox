package faces

// Which way of finding faces suits a server, by its memory (the owner, 2026-12-09): the setup asks with
// this one chosen, and the admin page marks it. Measured while reading photos (ADR 0056): Light holds about
// 0.5 GB, ArcFace about 1.2 GB, KeptBox itself some 60 MB. A small machine (a 1 or 2 GB board or VPS) is
// better off without; a usual one has room for Light; with 8 GB or more ArcFace, the surer, fits beside
// everything else.
const (
	lightFrom   = 3 << 30
	arcFaceFrom = 8 << 30
)

// Recommended is the choice for a machine with that much memory in bytes; Light when it is not known.
func Recommended(memory int64) string {
	switch {
	case memory <= 0:
		return Light
	case memory < lightFrom-(256<<20): // a "4 GB" board reports a little less than 4 GB; "3 GB" a little less than 3
		return Off
	case memory < arcFaceFrom-(512<<20): // so does an 8 GB machine, its graphics' share taken
		return Light
	default:
		return ArcFaceName
	}
}
