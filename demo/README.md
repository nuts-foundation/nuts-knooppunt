# GF Gebruikersbeproeving — Klikbare Demoschermen

Statische, backend-loze HTML/JS-demonstratie voor de drie eindgebruikerssessies van de Generieke Functies (GF) gebruikersbeproeving ([nuts-knooppunt#636](https://github.com/nuts-foundation/nuts-knooppunt/issues/636)), afgestemd op **CIBG Dezi v0.9 (7 dec 2026)**, **Dezi Test Suite v1.1 (4 nov 2026)** en **MinVWS GF FHIR IG v26.2.0 (3 dec 2026)**:

1. **Scenario 1 — GHZ eOverdracht** (*Nedap Ons + Open Line Vitaly*): directe Dezi-login op neutraal `auth.dezi.nl`-scherm (1 werkgever → `Kies profiel` overgeslagen, lege `rol_code`), lokalisatie via **NVI (alleen URA's) → LRZa (namen/endpoints)** en afspraken ophalen (Zorgboerderij → Woonlocatie), eOverdracht + wondbehandelplan adresseren via LRZa (`HealthcareService` + `Location` op Workflow Task, `eoverdracht-sd.puml` stap 1–7), en ontvangst + realistische A4 PDF-weergave in `Locatietaken` / `Ketenverkeer`.
2. **Scenario 2 — GGZ Netwerkzorg** (*Nedap Ons + Dezi + MijnMitz*): toestemming (met realistische Mitz-notificatie via abonnement) & vindbaarheid bij start, psychiater-consult + verslag terugsturen op veronderstelde toestemming, freelance ambulant verpleegkundige met volledige Dezi-login (`Kies profiel` + Optie 1 URA-mismatch-blokkade), en begeleider-inzage met lokale ECD-rolfiltering + variant-toggles (*Toggle A: geen BIG-rol in Dezi* en *Toggle B: melding buiten rolprofiel vs. niets zichtbaar*).
3. **Scenario 3 — Proactieve Zorgplanning (PZP)** (*Open Line Vitaly + Nedap Ons + MijnMitz*): huisarts legt PZP vast (HIS-SSO met optionele ochtend-login replay), wijkverpleegkundige bekijkt PZP en slaat eigen afspraken op in Ons (NVI-aanmelding + Mitz `abonneren`), SEH ziet wijkverpleging eerst niet (met rol-toggle SEH-vpk vs. SEH-arts, *Variant B: "geen reactie"* en *Variant D: losse Vitaly Dezi-login + Optie 1 URA-mismatch-blokkade*), Mevr. Jansen zet met hulp van haar dochter (eigen DigiD) toestemming aan in MijnMitz, en SEH herbevraagt met zichtbare wijkverpleging.

Zie ook [**TECHNICAL-FAQ.md**](./TECHNICAL-FAQ.md) voor de technische FAQ per generieke functie (Dezi, NVI/PRS, LRZa, Mitz en Autorisatie) ter voorbereiding op de review met Joris.

## Ontwerpprincipe

- **Authentieke EPD/ECD-schermen zonder verzonnen GF-chrome:** Nedap Ons en Open Line Vitaly worden getoond zoals ze er in de praktijk uitzien — zonder verzonnen Dezi/SSO-badges of technische metadata in de zorgapplicatie.
- **Alles onder de motorkap in de GF Viewer:** De inklapbare **GF Viewer** aan de rechterzijde toont de actieve Dezi v0.9 `verklaring`, de inlogroute (directe Dezi OIDC-login vs. lokale HIS/ZIS-SSO via IdP/broker), NVI/LRZa/Mitz-verzoeken en expliciete aannames.
- **Neutraal Dezi-scherm (`auth.dezi.nl`):** Directe Dezi-inlog verlaat de EPD-chrome en toont uitsluitend echte Dezi-velden (`naam`, `dezi_nummer`, `abonnee_naam` + URA, optionele BIG `rol_code`/`rol_naam`), zonder afdeling, patiëntcontext of lokale functietitel.

## Gebruik

Open [`index.html`](./index.html) direct in een browser (geen Docker, backend, build-stap of internetverbinding nodig), of start een lokale statische webserver vanuit de **hoofdmap van deze repository**:

```bash
python3 -m http.server 8742 --directory demo
```

Of vanuit de map `demo/` zelf:

```bash
python3 -m http.server 8742
```

### Bediening tijdens de sessie
- **Presentatiebalk (onderaan) met voortgangsbalk:** standaard verborgen — beweeg de muis naar de onderrand om de balk te openen (of druk op `P` om vast te zetten). Bevat een slanke voortgangsbalk per scenario (ook zichtbaar in de ingeklapte onderrand), scenariokeuze, `‹ Vorige` / `Volgende ›`, stapknoppen, contextuele variant-toggles (waaronder in stap `2.1` de schakelaar **`Mitz-route`**: *Eigen telefoon (cutscene)* vs. *Samen naar MijnMitz (XIS)*), `Presentatiehulp`, `GF Viewer` en `Reset` (zet alleen het huidige scenario terug; de andere twee scenario's blijven behouden; er wordt bewust geen `localStorage` gebruikt).
- **Reviewmodus (`T`, nu standaard AAN voor de reviewronde met Tineke):** begeleide `‹ Vorige` / `Volgende ›`-tour langs alle technische en inhoudelijke wijzigingen na de review met Joris + 4 expliciete voorstellen met afweging en `Akkoord` / `Bespreken`-notities (met 1-klik export naar klembord voor Slack). Sluit met één klik op **`Schone demo`** of open direct schoon via `?review=0`.
- **Presentatiehulp (`H`):** standaard uit zodat EPD/ECD-schermen volledig authentiek blijven. Zet aan (of open met `?help=1`) voor een loszwevende, niet-EPD balk met korte stapinstructie en door-klikknoppen.
- **Klik-hulp (paarse overlay):** klik op een niet-klikbaar deel van het scherm of een modal om alle actieve klikbare knoppen kort paars te laten oplichten.
- **GF Viewer (rechterzijde) met interactieve tijdlijn & gesynchroniseerde langzame modus:** standaard ingeklapt tijdens het verhaal; open met één klik op het tabblad **`GF Viewer`** rechts (of druk op `G`). Toont de 4 landelijke generieke functies (*Authenticatie*, *Lokalisatie*, *Adressering*, *Toestemming*) bovenin met bewegende pijlen/pakketten, en *Autorisatie (aan de bron)* op het bronblok.
  - **Interactieve tijdlijn:** klik onder het diagram op individuele substappen (bijv. `1. NVI`, `2. LRZa`, `3. Mitz`, `4. Gegevens`) of gebruik `‹` / Play-Pauze / `›` om stap-voor-stap door de keten te lopen — het hoofdscherm (EPD/ECD) beweegt synchroon mee (bijv. eerst alleen URA-nummers uit de NVI, daarna namen/endpoints uit het LRZa, en pas daarna de medische gegevens).
  - **Langzaam + snelheidsschuifregelaar (`1s`–`8s`, standaard `4s`):** schakel **`Langzaam`** (`S`) in om elke gebruikersactie automatisch synchroon en vertraagd af te spelen op zowel het hoofdscherm als de GF Viewer.
  - Schakel tussen **Functioneel** (helder Nederlands) en **Technisch** (`NVI + PRS`, `GF-LOC-5`, `LRZa / mCSD`, `POST /mitz/Subscription`, FHIR/OIDC/XACML-verzoeken met geredigeerde BSN's).
- **Directe deeplinks:** open elke stap of subweergave direct via queryparameters, bijvoorbeeld `?step=1.1&view=digid`, `?step=1.1&view=pull&gf=1&slow=1&speed=3`, `?step=1.3&view=doc`, `?step=2.1&mitzmode=samen&view=mitz`, `?step=2.4&view=fetched&gf=1` of `?step=3.1&tab=grenzen&help=1`.
- **Sneltoetsen:** `←` / `→` (vorige/volgende stap), `T` (begeleide reviewmodus aan/uit), `G` (GF Viewer open/dicht), `S` (GF Viewer gesynchroniseerd langzaam aan/uit), `H` (Presentatiehulp aan/uit), `P` (presentatiebalk vastzetten), `R` (huidig scenario resetten), `Esc` (dialoog sluiten). Sneltoetsen worden genegeerd bij geopende dialogen, in invoervelden en bij toetscombinaties met `Cmd`/`Ctrl`/`Alt`.

> **Let op:** Alle patiënten, zorgverleners, BSN's, URA's en schermen zijn volledig gesimuleerd met fictieve gegevens. Open aannames (zoals Dezi-schermen, niet-BIG rolcodes, Dezi-SSO en NVI-weergave bij ontbrekende toestemming) zijn expliciet gemarkeerd in de GF Viewer.
