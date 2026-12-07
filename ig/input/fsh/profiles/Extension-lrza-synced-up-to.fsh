Extension: LrzaSyncedUpTo
Id: lrza-synced-up-to
Title: "LRZA synced up to"
Description: "The LRZA time up to which all LRZA changes are in the Query Directory: the _since value of the next LRZA sync. It is the LRZA's own Bundle.meta.lastUpdated, in RFC 3339 with up to nanosecond precision, so the Knooppunt's clock doesn't come into it."
Context: Basic
* ^status = #draft
* ^experimental = false
* value[x] 1..1
* value[x] only instant
