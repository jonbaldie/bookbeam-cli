package credentials

import (
	"regexp"
	"strings"
)

const Mask = "********"

const name = `(?i)(token|api[-_ .]*key|secret|password|authorization)`

var field = regexp.MustCompile(name + `$`)
var assignment = regexp.MustCompile(name + `["']?\s*[:=]`)
var bearer = regexp.MustCompile(`(?i)\bbearer\s+([^\s]+)`)
var validation = regexp.MustCompile(`(?i)^\s*((is |was |has )?(missing|required|invalid|expired|revoked)|must (be|contain|have) (at least |at most |exactly )?[0-9]+ (characters?|digits?|letters?)( long)?)[.!]?$`)

func Sensitive(key string) bool {
	switch key {
	case "next_page_token", "previous_page_token", "has_password":
		return false
	}
	return field.MatchString(key)
}

func RedactError(message, token string) string {
	if token != "" {
		message = strings.ReplaceAll(message, token, Mask)
	}
	if match := assignment.FindStringIndex(message); match != nil {
		end := match[1]
		if message[end-1] != ':' || !validation.MatchString(message[end:]) {
			return Mask
		}
	}
	for _, match := range bearer.FindAllStringSubmatch(message, -1) {
		if !strings.EqualFold(strings.TrimRight(match[1], ".,!?:"), "token") {
			return Mask
		}
	}
	return message
}
