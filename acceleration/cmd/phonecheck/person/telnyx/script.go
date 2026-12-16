package telnyx

import (
	"fmt"
	"time"
)

const markerSentence = "This is a phonecheck test call."

// dialScript is what the person says on an inbound call: a short pause, the marker, then
// silence for the talk time so the router's session stays up. Keys, when given, are pressed
// right after the marker. TeXML takes the same verbs as TwiML.
func dialScript(talk time.Duration, digits string) string {
	var keys string
	if digits != "" {
		keys = fmt.Sprintf(`<Play digits="%s"/>`, digits)
	}
	return fmt.Sprintf(`<Response><Pause length="5"/><Say>%s</Say>%s<Pause length="%d"/><Hangup/></Response>`,
		markerSentence, keys, int(talk.Seconds()))
}
