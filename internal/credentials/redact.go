package credentials

import "regexp"

const Mask = "********"

const name = `(?i)(token|api[-_ .]*key|secret|password|authorization)`

var field = regexp.MustCompile(name + `$`)
var assignment = regexp.MustCompile(name + `["']?\s*[:=]|\bbearer\s+\S`)

func Sensitive(key string) bool {
	return field.MatchString(key)
}

func RedactError(message string) string {
	if assignment.MatchString(message) {
		return Mask
	}
	return message
}
