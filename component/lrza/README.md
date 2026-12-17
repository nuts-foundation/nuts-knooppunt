# LRZA synchronization

Knooppunt copies resources from the central LRZA into the local Query Directory, one page at a time. Two locks keep
syncs from overlapping: the process lock allows one sync per Knooppunt instance, and the global lock one sync across all
instances that share the Query Directory. The global lock and the synced-up-to time (the `_since` of the next
incremental sync) are `Basic` resources in the Query Directory, with codes `sync-lock` ([globallock.go](globallock.go))
and `sync-state` ([syncstate.go](syncstate.go)). Instances share them when they use the same `lrza.lrzabaseurl` and
`lrza.querybaseurl`.

## Overview

```mermaid
flowchart TD
    trigger["POST /lrza/update, or a queued sync after a write through /lrza/fhir (5 s delay)"] --> process
    process["Take the process lock"] --> read
    read["Read the global lock"] --> later
    later{"Covered by a later sync?"} -->|yes| covered(["Return covered"])
    later -->|no| held{"Another instance holds a live lease?"}
    held -->|yes| wait["Wait 10 s"]
    wait --> read
    held -->|"no: free, or lease expired"| claim["Claim the global lock with If-Match"]
    claim --> saved{"Synced-up-to time saved?"}
    saved -->|no| full["Full sync: search current resources"]
    saved -->|yes| incremental["Incremental sync: _history since the synced-up-to time"]
    full --> pages
    incremental --> pages
    pages["Write each page with data in one transaction, together with the global lock"] --> finish
    finish["Release the global lock and, if needed, save the synced-up-to time, in one transaction"] --> completed(["Return completed"])
```

Taking the global lock:

- A later sync is an incremental sync that claimed the lock after this call came in and has completed since.
- A missing lock is first created without a holder. When another instance claims the lock first, the sync reads it
  again.

On an error, the sync tries to release the global lock if it still holds it.

## How instances coordinate

```mermaid
sequenceDiagram
    participant A as Instance A
    participant QD as Query Directory
    participant B as Instance B
    A->>QD: Claim the global lock, If-Match version 1
    QD-->>A: Version 2
    A->>QD: Page 1 and a lock write, If-Match version 2
    QD-->>A: Version 3
    Note over A: A's entire process pauses<br/>for over 10 minutes
    B->>QD: Read the global lock
    Note over B: Lease expired
    B->>QD: Claim the global lock, If-Match version 3
    QD-->>B: Version 4
    A->>QD: Page 2 and a lock write, If-Match version 3
    QD-->>A: Stale lock version, the whole page is rejected
```

Every data page carries a lock write with If-Match on the version of the previous write, and a FHIR transaction applies
all of its entries or none. Once another instance has claimed the lock, a delayed page of the previous holder is
rejected as a whole.

Lock writes renew a ten-minute lease. Every data page writes the lock, and a page without data does so once a minute
has passed since the last write. A watchdog cancels the sync after five minutes without a page, half the lease.
Another instance can claim the lock once its own clock is ten minutes past the Query Directory's last lock write, so
keep the clocks of the instances and the Query Directory close.

An incremental sync records the sequence of its claim in the lock (`completedClaim`) when it finishes successfully. A
call reads the lock's sequence when it comes in, so a higher `completedClaim` means a sync that started after the call
has completed: `POST /lrza/update` then returns `covered` without counts, instead of `completed` with the counts of its
own sync.

## Why the start time matters

A full sync searches current resources, so it never sees deletions. Its first data page records in the lock when the
sync started: the LRZA's timestamp of the first result page, or the local start minus two seconds without one. Whichever
instance completes the full sync saves that original time as the synced-up-to time, also after an interruption. The next
incremental sync then picks up the deletions since that time. An incremental sync advances the synced-up-to time only
when it applies changes.

See [scheduling and restarts](../../docs/INTEGRATION.md#lrza-synchronization-and-restarts) and
[capacity and timeouts](CAPACITY.md).
