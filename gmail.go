package main

import "strings"

// gmailKey is the inbox a Gmail address reaches: Gmail ignores dots and
// anything after a + before the @, and googlemail.com is gmail.com. Any
// other address is itself.
func gmailKey(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	user, domain, ok := strings.Cut(email, "@")
	if !ok || (domain != "gmail.com" && domain != "googlemail.com") {
		return email
	}
	user, _, _ = strings.Cut(user, "+")
	return strings.ReplaceAll(user, ".", "") + "@gmail.com"
}
