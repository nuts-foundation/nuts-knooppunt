package lrza

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

// The synced-up-to time is the LRZA time up to which all LRZA changes are in the query directory: the
// _since value for the next sync. It's stored in the query directory as a Basic resource, so it survives
// a restart, and wiping the query directory also removes it (so the next sync is a full one).
const (
	syncStateCodeSystem   = "http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza"
	syncStateCode         = "sync-state"
	syncStateExtensionURL = "http://nuts-foundation.github.io/nuts-knooppunt/StructureDefinition/lrza-synced-up-to"
	// syncStateSource is the Basic resource's meta.source: the Knooppunt's LRZA component wrote it, it isn't
	// copied from the LRZA.
	syncStateSource = "http://nuts-foundation.github.io/nuts-knooppunt/lrza"
)

// syncStateID is the id of the Basic resource, derived from the LRZA base URL (see localID).
func (c *Component) syncStateID() (string, error) {
	_, id, err := localID(c.config.LRZABaseUrl, "Basic", syncStateCode)
	return id, err
}

// loadSyncedUpTo reads the synced-up-to time and the sync-state's version. It's the zero time (a full sync) and no
// version when none is saved. An unusable saved time is an error, not a full sync: a full sync misses deletions, then
// saves a new time, so deletions since the saved time would be lost silently. A sync-state without a version is an
// error too: the save is conditional on it.
func (c *Component) loadSyncedUpTo(ctx context.Context) (syncedUpTo time.Time, version string, err error) {
	id, err := c.syncStateID()
	if err != nil {
		return time.Time{}, "", err
	}
	var basic fhir.Basic
	var status int
	err = c.fhirQueryClient.ReadWithContext(ctx, "Basic/"+id, &basic, fhirclient.ResponseStatusCode(&status))
	if status == http.StatusNotFound || status == http.StatusGone {
		return time.Time{}, "", nil
	}
	if err != nil {
		return time.Time{}, "", fmt.Errorf("failed to read LRZA synced-up-to time from query directory: %w", err)
	}
	if basic.Meta == nil || basic.Meta.VersionId == nil || *basic.Meta.VersionId == "" {
		return time.Time{}, "", fmt.Errorf("LRZA sync-state in query directory has no version (Basic/%s)", id)
	}
	for _, ext := range basic.Extension {
		if ext.Url == syncStateExtensionURL && ext.ValueInstant != nil {
			if syncedUpTo, err := time.Parse(time.RFC3339Nano, *ext.ValueInstant); err == nil {
				return syncedUpTo, *basic.Meta.VersionId, nil
			}
		}
	}
	return time.Time{}, "", fmt.Errorf("invalid LRZA synced-up-to time in query directory (Basic/%s)", id)
}

// syncStateEntry is a transaction entry saving the synced-up-to time, conditional on version when it is set (the
// sync-state's version when the sync started; empty when there was none). Only a sync holding the lock writes it, in
// the transaction that releases the lock.
func (c *Component) syncStateEntry(syncedUpTo time.Time, version string) (fhir.BundleEntry, error) {
	id, err := c.syncStateID()
	if err != nil {
		return fhir.BundleEntry{}, err
	}
	basic := fhir.Basic{
		Id:   &id,
		Meta: &fhir.Meta{Source: new(syncStateSource)},
		Code: fhir.CodeableConcept{
			Coding: []fhir.Coding{{System: new(syncStateCodeSystem), Code: new(syncStateCode)}},
		},
		Extension: []fhir.Extension{{Url: syncStateExtensionURL, ValueInstant: new(syncedUpTo.Format(time.RFC3339Nano))}},
	}
	resourceJSON, err := json.Marshal(basic)
	if err != nil {
		return fhir.BundleEntry{}, err
	}
	entry := fhir.BundleEntry{
		Resource: resourceJSON,
		Request:  &fhir.BundleEntryRequest{Method: fhir.HTTPVerbPUT, Url: "Basic/" + id},
	}
	if version != "" {
		entry.Request.IfMatch = new(weakETag(version))
	}
	return entry, nil
}
