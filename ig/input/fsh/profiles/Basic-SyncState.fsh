Profile: LrzaSyncState
Parent: Basic
Id: lrza-sync-state
Title: "LRZA sync state"
Description: """
The Basic resource in which the Knooppunt keeps the state of the LRZA synchronization in the mCSD Query Directory
(component/lrza/syncstate.go), so a restart doesn't cause a full sync. Its id is a name-based UUID derived from the
LRZA base URL. Applications reading the Query Directory can ignore it. Deleting it
(`DELETE [base]/Basic?code=http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza|sync-state`) makes the next
sync a full one. See requirement QD-14.
"""
* ^status = #draft
* ^experimental = false
* meta 1..1
* meta.source 1..1
* meta.source = "http://nuts-foundation.github.io/nuts-knooppunt/lrza"
* code from KnooppuntLrzaSyncStateCodes (required)
* code.coding 1..1
* code.coding = KnooppuntLrzaCodes#sync-state
* extension contains LrzaSyncedUpTo named syncedUpTo 1..1
* subject 0..0
* author 0..0

Instance: lrza-sync-state-example
InstanceOf: LrzaSyncState
Title: "LRZA sync state"
Description: "The LRZA sync state after a sync that read the LRZA's changes up to 10:15:30.123456789 UTC."
Usage: #example
* id = "6f6f3d0e-6f8c-5d3e-9c7a-1f4e2b5a8c9d"
* meta.source = "http://nuts-foundation.github.io/nuts-knooppunt/lrza"
* code.coding = KnooppuntLrzaCodes#sync-state
* extension[syncedUpTo].valueInstant = "2026-11-27T10:15:30.123456789Z"
// A narrative of its own: the generated one links meta.source, which is an identifier of the Knooppunt's LRZA
// component, not a page.
* text.status = #generated
* text.div = """<div xmlns="http://www.w3.org/1999/xhtml"><p>LRZA sync state, written by the Knooppunt's LRZA component (meta.source <code>http://nuts-foundation.github.io/nuts-knooppunt/lrza</code>): all LRZA changes up to <code>2026-11-27T10:15:30.123456789Z</code> are in the Query Directory.</p></div>"""
