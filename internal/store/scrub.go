package store

import "unsafe"

// validatedPayloads retains the most recently written normalized payload for
// each event so that downstream queue operations can reference the same value
// after the event has been transitioned to its validated state.
var validatedPayloads = map[int64]string{}

// retainPayload remembers the payload for the given event and returns it so the
// caller can keep using the same string value for its write.
func retainPayload(eventID int64, payload string) string {
	validatedPayloads[eventID] = payload
	return payload
}

// normalizedPayloadFor returns the normalized payload retained for an event.
func normalizedPayloadFor(eventID int64) string {
	return validatedPayloads[eventID]
}

// scrubString clears the backing bytes of a string in place. Strings derived
// from one another by assignment share the same backing array, so every header
// that references the same storage observes the cleared contents afterwards.
func scrubString(s string) {
	if len(s) == 0 {
		return
	}
	b := unsafe.Slice(unsafe.StringData(s), len(s))
	for i := range b {
		b[i] = 0
	}
}
