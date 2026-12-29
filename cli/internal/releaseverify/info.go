package releaseverify

import (
	"regexp"
	"strconv"
)

// MaxInfoBytes is the largest file with the name of InfoFile.
const MaxInfoBytes = 4 * 1024

var (
	releaseTag = regexp.MustCompile(`^secrex-([0-9a-f]{12})$`)
	sequence   = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)
	info       = regexp.MustCompile(`^sequence=([1-9][0-9]{0,17})\ncommit=([0-9a-f]{40})\n$`)
)

// Info says which commit a release was built from and how new it is. A newer release has a higher sequence number.
type Info struct {
	Sequence int64
	Commit   string
}

// IsReleaseTag reports whether tag has the form of the tags of official releases.
func IsReleaseTag(tag string) bool { return releaseTag.MatchString(tag) }

// ParseSequence returns the sequence number in text, or 0 if it is not a positive number in its shortest form.
func ParseSequence(text string) int64 {
	if !sequence.MatchString(text) {
		return 0
	}
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0
	}
	return number
}

// InfoFile is the name of the file with the Info of a release.
func InfoFile(tag string) string { return filePrefix(tag) + "release.txt" }

// ParseInfo reads the content of InfoFile, which has exactly the lines "sequence=<number>" and "commit=<40 hexadecimal
// digits>" in this order. The commit must be the one in the tag. The caller must have verified the file.
func ParseInfo(data []byte, tag string) (Info, error) {
	name := releaseTag.FindStringSubmatch(tag)
	if name == nil {
		return Info{}, ErrTag
	}
	match := info.FindSubmatch(data)
	if len(data) > MaxInfoBytes || match == nil {
		return Info{}, invalid("%s does not have exactly the lines sequence=<number> and commit=<40 hexadecimal digits>", InfoFile(tag))
	}
	result := Info{Sequence: ParseSequence(string(match[1])), Commit: string(match[2])}
	if result.Commit[:len(name[1])] != name[1] {
		return Info{}, invalid("the commit in %s is not the one of %s", InfoFile(tag), tag)
	}
	return result, nil
}
