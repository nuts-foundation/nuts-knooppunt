# Technische FAQ per Generieke Functie (GF Gebruikersbeproeving)

Beknopt technisch naslagwerk per generieke functie voor de voorbereiding en de review met Joris Scharp (gebaseerd op CIBG Dezi v0.9 van 7 dec 2026, Dezi Test Suite v1.1 van 4 nov 2026, Pilot Suite 1.0 van 2 dec 2026, NVI IG 26.1.1, Formelio PoC 12 en `nuts-knooppunt` v0.12.0).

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

### 2.1 Wat staat er in de NVI?
- Alleen een **verwijzing (pointer)** op basis van een gepseudonimiseerd BSN (via PRS) + bronaanduiding (`custodian` URA) + datacategorie. Er wordt **geen inhoudelijke dossierdata** in de NVI opgeslagen.

### 2.2 Wat ziet een vrager bij ontbrekende toestemming of afwezige bron?
- **Standaard (NVI IG 26.1.1):** Geweigerde of afwezige bronnen mogen niet worden getoond, zodat het niet tonen van gegevens geen gevoelige behandelrelatie verraadt (bijv. stap 3.3: wijkverpleging ontbreekt volledig vóór Mitz-toestemming).
- **Discussievariant in demo:** In stap 3.3 kan via *Variant B* de alternatieve weergave *"Geen reactie"* worden besproken met eindgebruikers (afweging patiëntveiligheid vs. privacy).

### 2.3 Gevoelige behandelrelaties (GGZ / Wmo)
- Het bestaan van een NVI-verwijzing bij een GGZ- of verslavingsinstelling kan al gevoelige informatie zijn. In stap 2.1 is daarom een expliciete vindbaarheidsschakelaar opgenomen als gespreksstarter voor de GGZ-sessie.

### 2.4 Landelijke vindbaarheid over regiogrenzen heen
- De NVI werkt landelijk: in stap 3.3 vindt Zuyderland MC (Zuid-Limburg) automatisch ook de cardiologiegegevens bij Catharina Ziekenhuis Eindhoven (buiten de eigen RSO-regio).

---

## 3. Adressering — LRZa (mCSD)

### 3.1 Organisaties en zorgdiensten (`HealthcareService`), geen individuele personen
- Het Landelijk Adresboek (LRZa / IHE mCSD) ontsluit **zorgorganisaties (URA)**, **zorgdiensten/afdelingen (`HealthcareService`)** en bijbehorende technische **endpoints** — geen losse medewerkers.
- In stap 1.2–1.3 toont de demo het verschil tussen adresseren op een specifieke afdeling (*Woonlocatie De Berk — Team Wonen*) versus de centrale voordeur (*Centrale administratie*), waar overdrachten blijven hangen.

### 3.2 Regio vs. landelijk zoeken
- Zorgverleners kunnen binnen de eigen regio zoeken én landelijk opschalen (bijv. *Stichting Philadelphia Zorg* in stap 1.2) via één adresboek.

---

## 4. Toestemming — Mitz (MijnMitz)

### 4.1 Granulariteit & twee registratieroutes (Eigen telefoon vs. Samen naar MijnMitz)
- In MijnMitz legt de burger één van drie keuzes vast: **Al jouw zorgaanbieders**, **Bepaalde zorgaanbieders** (per officiële categorie zoals *Huisartsen en huisartsenposten*, *Apotheken*, *Ziekenhuizen*, *Verpleging en verzorging*, *Laboratoria*, *GGZ*, *Overige zorg*) of **Geen enkele zorgaanbieder**.
- **Twee echte VZVZ-routes (omschakelbaar in stap 2.1):**
  1. **Standaard (eigen telefoon + DigiD):** Cliënt logt zelf in op `profiel.mijnmitz.nl` — er zit geen knop in het ECD (getoond als donkere cutscene met telefoon).
  2. **Samen naar MijnMitz (XIS-knop via SSO):** Voor minder digitaal vaardige cliënten opent de zorgverlener vanuit het XIS via UZI/SSO direct dezelfde MijnMitz-schermen met vooraf ingevuld BSN (geen DigiD van cliënt nodig, altijd in diens aanwezigheid). Vandaag vooral beschikbaar bij apotheken en huisartsen; inzet in Nedap Ons / Wmo is in de demo als aanname gemarkeerd.
- Toestemming werkt direct door bij de eerstvolgende opvraag (stappen 3.4 → 3.5).

### 4.2 Veronderstelde toestemming bij eOverdracht
- Binnen het VWS-kader voor afgesproken **eOverdracht** (stappen 1.2–1.3) geldt veronderstelde toestemming; er is dan geen losse Mitz-toestemmingscheck op het overdrachtsbericht vereist.

### 4.3 Rolvereiste bij Mitz-bevraging
- In de huidige Knooppunt-/Mitz-inrichting vereist een Mitz-bevraging een erkende rolcode. Wat dit betekent voor niet-BIG begeleiders (`rol_code: null`) wordt getoond via *Toggle A* in stap 2.4.

---

## 5. Autorisatie

### 5.1 Bronautorisatie vs. lokale EPD-autorisatie
- **Bronautorisatie (GF-keten):** De bronorganisatie beoordeelt bij elke opvraag of identiteit, URA, BIG-rolcode en Mitz-toestemming toegang geven en filtert niet-toegestane documenten aan de bron weg (stap 2.4: psychiaterverslag weggelaten voor begeleider; standaardregel *"geen recht is niets zien"*).
- **Lokale EPD-autorisatie (geen nieuw GF-effect):** Het verschil tussen wat een **SEH-verpleegkundige** en een **SEH-arts** in Open Line Vitaly ziet en mag bewerken (stap 3.3–3.5) is bestaande lokale autorisatie binnen Zuid-Limburg. De demo markeert dit expliciet in de GF Viewer om misverstanden bij eindgebruikers te voorkomen.

### 5.2 Melden vs. verzwijgen van afgeschermde documenten
- Standaard verzwijgt het systeem afgeschermde documenten (*"geen recht is niets zien"*). Via *Toggle B* in stap 2.4 kan de gespreksleider optioneel bespreken of een melding (*"1 document afgeschermd voor uw rol"*) wenselijk of juist onwenselijk is.
