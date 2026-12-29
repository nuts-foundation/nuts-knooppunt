# Technische FAQ per Generieke Functie (GF Gebruikersbeproeving)

Beknopt technisch naslagwerk per generieke functie voor de gebruikersbeproeving en de afstemming met Joris Scharp, Open Line en Nedap (gebaseerd op CIBG Dezi v0.9 van 7 dec 2026, Dezi Test Suite v1.1 van 4 nov 2026, Pilot Suite 1.0 van 2 dec 2026, **MinVWS GF FHIR IG v26.2.0** van 3 dec 2026, Formelio PoC 12 en `nuts-knooppunt` v0.12.0).

---

## 1. Identificatie & Authenticatie — Dezi (CIBG)

### 1.1 Clientregistratie-ambiguïteit (per systeem vs. per organisatie vs. per paar)
- **Vastgesteld:** Het *Aanvraagformulier DEZI 01.1* (veld 1.9) laat één OIDC-client voor meerdere organisaties toe (*"organisatie(s)"*), terwijl *Koppelvlakspecificatie Dezi v0.9* (§4.3.3) spreekt over *"abonnee per systeem een certificaat"* en de voorbeelden in veld 1.1/1.2 één organisatie + één systeem noemen.
- **Praktijk tot nu toe:** Formelio PoC 12 gebruikte één Keycloak-client (`oidc-dezi`) voor alle bronsystemen en organisaties.
- **Open punt:** De definitieve *Technische Aansluitdocumentatie* van CIBG is nog niet gepubliceerd.

### 1.2 Geen `login_hint` of organisatie-scoping op `/authorize`
- **Vastgesteld:** Dezi v0.9 kent **geen** `login_hint`- of URA-parameter op `/authorize`. Een gebruiker met meer dan één werkgeversprofiel kiest daarom altijd zelf in het neutrale Dezi-scherm (`Kies profiel`, Test Suite v1.1 §3.2). Bij precies één werkgeversprofiel slaat Dezi `Kies profiel` automatisch over.
- **Gevolg voor EPD/ECD (Optie 1 mismatch-blokkade):** Een multi-org gebruiker kan een verkeerde organisatie aanklikken in Dezi. Het doelsysteem moet daarom na terugkomst `verklaring.abonnee_nummer` (URA) valideren tegen de verwachte organisatie en toegang blokkeren met een heldere foutmelding.
- **Aanname in de demo:** Deze client-side URA-controle (gesignaleerd door Rein Krul en Openline) is een afgeleide beveiliging in het EPD/ECD — géén officieel CIBG-foutscherm.
- **Twee functies binnen één organisatie (advies Joris, 24 dec):** Geen apart Dezi-scherm toevoegen voor meerdere rollen binnen één organisatie (een Dezi-profiel koppelt medewerker aan zorgaanbieder; functies binnen GGZ Midden worden in *Ons Autorisatie* ingericht). Gebruik dit in stap `2.3` als verbale bespreekvraag: *"Stel dat je bij GGZ Midden als verpleegkundige én als teamcoördinator werkt. Welke informatie heb je per functie nodig? Hoe werkt dat nu in Ons?"*

### 1.3 Geen native SSO en geen uitlog (logout)
- **Vastgesteld:** Dezi levert **geen SSO** tussen applicaties en ondersteunt geen logout (`frontchannel_logout_supported: false`).
- **Gevolg voor HIS/ZIS → Vitaly:** Wanneer Vitaly vanuit een HIS of ZIS zonder extra inlogscherm opent (stappen 1.2, 3.1, 3.3, 3.5), draagt een lokale **IdP/broker** (bijv. Entra ID of Bastion in de PoC) de ochtendsessie over.
- **Open punt:** CIBG heeft IdP/broker-constructies voor SSO nog niet formeel gespecificeerd of goedgekeurd.

### 1.4 Geen afdelingen, patiëntcontext of lokale functietitels in Dezi
- **Vastgesteld:** De Dezi-`verklaring` bevat uitsluitend `dezi_nummer`, naam (`voorletters`/`achternaam`), `abonnee_naam` + `abonnee_nummer` (URA) en optioneel een officiële BIG-rol (`rol_code`, `rol_naam`, `rol_code_bron`).
- **Gevolg:** Afdelingen, teams, patiëntcontext en lokale functietitels (zoals *SEH-verpleegkundige* of *ambulant begeleider*) staan nooit in Dezi en blijven volledig lokaal in het EPD/ECD.

### 1.5 Optionele BIG-rolcode (`rol_code`) voor niet-BIG beroepen
- **Vastgesteld:** `rol_code` is optioneel in Dezi v0.9 (alleen BIG-geregistreerde / beschermde titels). Zorgmedewerkers zonder BIG-registratie (zoals dagbestedings- en Wmo-begeleiders in stappen 1.1 en 2.4) ontvangen `rol_code: null`.
- **Gevolg:** Lokale toegang tot het eigen ECD (Ons) werkt normaal via koppeling op `dezi_nummer`, maar externe opvragingen kunnen stuklopen op bronautorisatie of Mitz-rolvereisten (zie ook `sandbox/app/dezi.go`). Niet-BIG rollen en mandaten zijn landelijk nog onopgelost.

### 1.6 Lokale inlog ≠ ketenauthenticatie
- **Vastgesteld:** Dezi authenticeert momenteel uitsluitend de **lokale inlog** bij een applicatie.
- **Praktijk in Knooppunt:** `nuts-knooppunt` v0.12.0 heeft de maatwerk PoC-wrapper (`DeziUserCredential`) laten vallen en gebruikt voorlopig een self-asserted `NutsEmployeeCredential` totdat VWS ketenauthenticatie specificeert.

### 1.7 Pilotstatus (Pilot Suite 1.0, 2 dec 2026)
- **Vastgesteld:** Vroege pilots zijn uitsluitend gericht op inloggen (*login-only*), leunen op UZI-migratie + schriftelijke toestemming van medewerkers, vereisen verplicht een alternatieve noodinlog en moeten vóór livegang worden afgebroken.
- **Planning & open punten:** Geplande livegang is **juli 2027**; wallet- en Digidentity-onderdelen zijn nog open.

---

## 2. Lokalisatie — NVI (+ PRS Pseudonimisering)

### 2.1 Wat staat er in de NVI (GF FHIR IG v26.2.0)?
- Sinds **GF FHIR IG v26.0.0** (actueel: **v26.2.0**, gepubliceerd 3 dec 2026) slaat de NVI per organisatie nog slechts één minimale **`Patient`-verwijzing** op: gepseudonimiseerd BSN (via PRS) + `managingOrganization` (URA) + client-id.
- Er staan **geen FHIR-datacategorieën**, **geen organisatienamen** en **geen inhoudelijke dossierdata** meer in de NVI (`DocumentReference` met datacategorieën is vervallen).
- **Aanmelden (`GF-LOC-1`):** Bij het registreren van een verwijzing in de NVI gebeurt **geen** Mitz-toestemmingscheck.

### 2.2 Zoeken (`GF-LOC-4` + `GF-LOC-5`) en verplichte vervolgstap via LRZa
- Bij het zoeken (`POST /nvi/Patient/_search`) filtert de NVI kandidaten eerst op zijn lokale LRZa-replica en stuurt daarna voor elke kandidaat-bron een **`HEAD` Authorization Decision (`GF-LOC-5`, timeout 1 seconde)**. De bron voert daar zijn beleid uit (inclusief Mitz-toestemmingscheck).
- De NVI retourneert uitsluitend `SUBSETTED` `Patient`-projecties met **alleen het URA-nummer** (géén naam, géén endpoint, géén reden waarom ontbrekende bronnen zijn weggelaten — *no reason leakage* / *fail-closed*).
- Omdat de NVI alleen URA's teruggeeft, moet de vrager direct daarna het **LRZa (mCSD)** bevragen om organisatienamen, locaties en FHIR-endpoints op te halen (zichtbaar als opeenvolgende stappen `1. NVI → 2. LRZa` in de GF Viewer).
- **Demo-keuze in stap 1.1:** In de demo tonen we Mitz visueel bij de stap *Gegevens ophalen* om het verhaal voor zorgverleners helder te houden, terwijl het tabblad *Technisch* in de GF Viewer de achtergrondcheck `GF-LOC-5` documenteert.
- **Discussievariant in stap 3.3:** Via *Variant B* kan de alternatieve weergave *"Geen reactie"* worden besproken met eindgebruikers (afweging patiëntveiligheid vs. privacy).

### 2.3 Gevoelige behandelrelaties (GGZ / Wmo)
- Het bestaan van een NVI-verwijzing bij een GGZ- of verslavingsinstelling kan al gevoelige informatie zijn. In stap 2.1 is daarom een expliciete vindbaarheidsschakelaar opgenomen als gespreksstarter voor de GGZ-sessie.

### 2.4 Landelijke vindbaarheid over regiogrenzen heen
- De NVI werkt landelijk: in stap 3.3 vindt Zuyderland MC (Zuid-Limburg) automatisch ook de cardiologiegegevens bij Catharina Ziekenhuis Eindhoven (buiten de eigen RSO-regio).

---

## 3. Adressering — LRZa (mCSD)

### 3.1 Organisaties, locaties en zorgdiensten (`HealthcareService` + `Location`)
- Het Landelijk Adresboek (LRZa / IHE mCSD) ontsluit **zorgorganisaties (URA)**, **zorgdiensten (`HealthcareService`)**, **locaties (`Location`)** en bijbehorende technische **endpoints** — geen individuele medewerkers.
- **eOverdracht Notified Pull (`docs/eoverdracht-sd.puml` stap 1–7):**
  1. De zender (SEH, stap 1.2) selecteert organisatie + zorgdienst/locatie uit het LRZa (technisch via de lokale mCSD query directory; in de UI bewust vereenvoudigd als *LRZa*) en zet de TA-routeringskenmerken `task-stu3-healthcareservice` en `task-stu3-location` op de Workflow `Task` (stap 1).
  2. De zender stuurt een pull-notificatie naar het `Twiin-TA-notification`-endpoint van de **geselecteerde zorgdienst** (`HealthcareService.endpoint`, stap 2–3).
  3. Het ontvangende ECD (Nedap Ons, stap 1.3) haalt de `Task` en bijbehorende `Composition`/PDF op (stap 4–6) en verzorgt zelf de interne routering naar de juiste team- of locatie-inbox op basis van de meegegeven `HealthcareService`/`Location`-kenmerken (stap 7; nog te bevestigen met Nedap voor Ons).
- In stap 1.2–1.3 toont de demo het verschil tussen adresseren op een specifieke locatie (*Woonlocatie De Berk — Team Wonen*) versus de centrale voordeur (*Centrale administratie*), waar overdrachten handmatig moeten worden uitgezet.

### 3.2 Regio vs. landelijk zoeken
- Zorgverleners kunnen binnen de eigen regio zoeken én landelijk opschalen (bijv. *Stichting Philadelphia Zorg* in stap 1.2) via één adresboek.

---

## 4. Toestemming — Mitz (MijnMitz)

### 4.1 Granulariteit & twee registratieroutes (Eigen telefoon vs. Samen naar MijnMitz)
- In MijnMitz legt de burger één van drie keuzes vast: **Al jouw zorgaanbieders**, **Bepaalde zorgaanbieders** (per officiële categorie zoals *Huisartsen en huisartsenposten*, *Apotheken*, *Ziekenhuizen*, *Verpleging en verzorging*, *Laboratoria*, *GGZ*, *Overige zorg*) of **Geen enkele zorgaanbieder**.
- **Twee echte VZVZ-routes (omschakelbaar in stap 2.1):**
  1. **Standaard (eigen telefoon + DigiD):** Cliënt logt zelf in op `profiel.mijnmitz.nl` — er zit geen knop in het ECD (getoond als donkere cutscene met telefoon). Voor volwassenen (16+) geldt in MijnMitz inloggen met **eigen DigiD** (in stap `3.4` helpt de dochter Mevr. Jansen dus met haar eigen DigiD).
  2. **Samen naar MijnMitz (XIS-knop via SSO):** Voor minder digitaal vaardige cliënten opent de zorgverlener vanuit het XIS via UZI/SSO direct dezelfde MijnMitz-schermen met vooraf ingevuld BSN (geen DigiD van cliënt nodig, altijd in diens aanwezigheid). Vandaag vooral beschikbaar bij apotheken en huisartsen; inzet in Nedap Ons / Wmo is in de demo als aanname gemarkeerd.
- **Delen vs. ontvangen:** In MijnMitz legt de burger vast welke zorgaanbieders gegevens **mogen delen** (*beschikbaar stellen*), niet wie ze mag ontvangen. In stap `2.1` toont Ons daarom expliciet of begeleiding (Welzijn Midden) gegevens van Jan mag delen.
- Toestemming werkt direct door bij de eerstvolgende opvraag (stappen 3.4 → 3.5).

### 4.2 Abonneren (`POST /mitz/Subscription`) en Mitz-notificaties (`Consent-Mitz-Notify|3.8.0`)
- Wanneer een zorgorganisatie eigen dossiergegevens vastlegt (bijv. stap 3.2, wijkverpleging slaat PZP-afspraken op in Ons), voert het ECD **geen** toestemmingscheck uit bij Mitz, maar **abonneert** het zich bij Mitz (`POST /mitz/Subscription`, reden `OTV`) op toekomstige toestemmingswijzigingen van die cliënt.
- Zodra een burger in MijnMitz toestemming opslaat of wijzigt (bijv. stap 2.1 of 3.4), stuurt Mitz alleen naar geabonneerde bronnen een `Consent-Mitz-Notify|3.8.0`-notificatiebundel met per categorie `permit` of `inactive` en bijbehorende Nederlandse tekst (zie `component/mitz/example/example_notification_bundle.xml`).

### 4.3 Veronderstelde toestemming bij eOverdracht en terugkoppeling op verwijzing
- Binnen het VWS-kader voor afgesproken **eOverdracht** (stappen 1.2–1.3) én voor **terugkoppeling van een consultverslag op een gerichte verwijzing** (stap 2.2, psychiater → huisarts) geldt veronderstelde toestemming binnen de behandel-/verwijsrelatie; er is geen losse Mitz-toestemmingscheck of handmatig toestemmingsvinkje op het verzendscherm vereist.
- **Open punt (stap 2.2, review Joris):** Nog te verifiëren of terugkoppeling van het consultverslag naar de huisarts als directe push of via notified pull (melding → HIS haalt op) verloopt; de scherminteractie in de demo blijft gelijk.

### 4.4 Rolvereiste bij Mitz-bevraging (*gesloten vraag*)
- In `nuts-knooppunt` (`component/pdp/mitz.go`) vereist een Mitz *gesloten vraag* verplicht een niet-lege `Subject.User.Role` (erkende rolcode). Wat dit betekent voor niet-BIG begeleiders (`rol_code: null`) wordt getoond via *Toggle A* in stap 2.4.

---

## 5. Autorisatie

### 5.1 Bronautorisatie (Knooppunt PDP) vs. lokale EPD-rolfiltering
- **Bronautorisatie (GF-keten / Knooppunt PDP):** De bronorganisatie beoordeelt via de PDP of identiteit, URA, BIG-rolcode en Mitz-toestemming toegang geven tot de brondienst (`pzp_gf/policy.rego`, `bgz/policy.rego`, `eoverdracht_sender/policy.rego`). **Belangrijke nuance uit de code:** De huidige Knooppunt-PDP filtert géén losse individuele documenten op rol aan de bron.
- **Lokale EPD-rolfiltering in stap 2.4:** Het niet tonen van het *Psychiatrisch consultverslag* voor de Wmo-begeleider in stap 2.4 is daarom gemodelleerd als **lokale rolfiltering in het ontvangende ECD (Nedap Ons)** (of toekomstige fijnmazige brondocument-filtering zodra landelijk gespecificeerd).
- **Lokale EPD-autorisatie in stap 3.3–3.5 (geen nieuw GF-effect):** Het verschil tussen wat een **SEH-verpleegkundige** en een **SEH-arts** in Open Line Vitaly ziet en mag bewerken is bestaande lokale autorisatie binnen Zuid-Limburg. De demo markeert dit expliciet in de GF Viewer om misverstanden bij eindgebruikers te voorkomen.

### 5.2 Melden vs. verzwijgen van afgeschermde documenten
- Standaard verzwijgt het systeem documenten buiten het rolprofiel (*"geen recht is niets zien"*). Via *Toggle B* in stap 2.4 kan de gespreksleider neutraal met deelnemers bespreken of een melding (*"1 rapportage buiten uw rolprofiel"*) wenselijk of juist onwenselijk is.
