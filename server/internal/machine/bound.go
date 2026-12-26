package machine

// Share is how much memory a program may take that KeptBox starts to read somebody's file, when atOnce of them run together:
// half of what there is, shared among them. Not less than a 4K film needs for its picture, and not more than an 8K one does.
func Share(atOnce int) int64 { return share(Memory(), atOnce) }

func share(memory int64, atOnce int) int64 {
	const least, most = 384 << 20, 1 << 30
	if memory <= 0 || atOnce <= 0 {
		return most
	}
	return min(most, max(least, memory/2/int64(atOnce)))
}
