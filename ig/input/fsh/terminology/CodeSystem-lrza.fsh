CodeSystem: KnooppuntLrzaCodes
Id: lrza
Title: "Knooppunt LRZA codes"
Description: "Codes of the Knooppunt's LRZA component, for the resources it writes to the mCSD Query Directory besides the copies of LRZA resources (component/lrza/syncstate.go)."
* ^status = #draft
* ^experimental = false
* ^caseSensitive = true
* ^content = #complete
* #sync-state "LRZA sync state" "The state of the LRZA synchronization: the LRZA time up to which all LRZA changes are in the Query Directory. See the LRZA sync state profile."

ValueSet: KnooppuntLrzaSyncStateCodes
Id: lrza-sync-state
Title: "LRZA sync state code"
Description: "The code of the LRZA sync state Basic resource."
* ^status = #draft
* ^experimental = false
* KnooppuntLrzaCodes#sync-state
