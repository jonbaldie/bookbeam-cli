package credentials

import "regexp"

const Mask = "********"

const name = `(?i)(token|api[-_ .]*key|secret|password|authorization)`

var field = regexp.MustCompile(name + `$`)
var assignment = regexp.MustCompile(name + `["']?\s*[:=]|\bbearer\s+\S`)

var validation = regexp.MustCompile(`(?i)^(invalid bearer token|invalid token: (expired|revoked|invalid)|password: must be at least [0-9]+ characters)[.!]?$`)

func Sensitive(key string) bool {
	switch key {
	case "next_page_token", "previous_page_token", "has_password":
		return false
	}
	return field.MatchString(key)
}

func RedactError(message string) string {
	if assignment.MatchString(message) && !validation.MatchString(message) {
		return Mask
	}
	return message
}
