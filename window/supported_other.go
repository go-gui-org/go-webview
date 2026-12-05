//go:build !windows && !(darwin && !ios) && !(linux && !android)

package window

// supported is false where glaze has no engine or a process cannot start
// a copy of itself: web, iOS, Android and the BSDs.
const supported = false
