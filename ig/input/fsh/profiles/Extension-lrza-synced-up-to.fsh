Extension: LrzaSyncedUpTo
Id: lrza-synced-up-to
Title: "LRZA synced up to"
Description: "The LRZA time up to which all LRZA changes are in the Query Directory. The next sync uses it as _since. It's the LRZA's own Bundle.meta.lastUpdated, with up to nanosecond precision, so the Knooppunt's clock plays no part."
Context: Basic
* ^status = #draft
* ^experimental = false
* value[x] 1..1
* value[x] only instant
