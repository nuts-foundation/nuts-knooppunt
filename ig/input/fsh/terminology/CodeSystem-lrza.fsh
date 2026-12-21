CodeSystem: KnooppuntLrzaCodes
Id: lrza
Title: "Knooppunt LRZA codes"
Description: "Codes for the resources the Knooppunt writes to the mCSD Query Directory next to its copies of LRZA resources."
* ^status = #draft
* ^experimental = false
* ^caseSensitive = true
* ^content = #complete
* #sync-state "LRZA sync state" "How far the LRZA sync got. See the LRZA sync state profile."

ValueSet: KnooppuntLrzaSyncStateCodes
Id: lrza-sync-state
Title: "LRZA sync state code"
Description: "The code of the LRZA sync state Basic resource."
* ^status = #draft
* ^experimental = false
* KnooppuntLrzaCodes#sync-state
