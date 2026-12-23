# GF Gebruikersbeproeving — Klikbare Demoschermen

Statische, backend-loze HTML/JS-demonstratie voor de drie eindgebruikerssessies van de Generieke Functies (GF) gebruikersbeproeving ([nuts-knooppunt#636](https://github.com/nuts-foundation/nuts-knooppunt/issues/636)), afgestemd op **CIBG Dezi v0.9 (7 dec 2026)** en **Dezi Test Suite v1.1 (4 nov 2026)**:

1. **Scenario 1 — GHZ eOverdracht** (*Nedap Ons + Open Line Vitaly*): directe Dezi-login op neutraal `auth.dezi.nl`-scherm (1 werkgever → `Kies profiel` overgeslagen, lege `rol_code`), gericht afspraken ophalen (Zorgboerderij → Woonlocatie), eOverdracht + wondbehandelplan adresseren naar specifieke afdeling (SEH via ZIS-SSO → Woonlocatie), en ontvangst in `Locatietaken` / `Ketenverkeer`.
2. **Scenario 2 — GGZ Netwerkzorg** (*Nedap Ons + Dezi + MijnMitz*): toestemming & vindbaarheid bij start, psychiater-consult + verslag terugsturen, freelance ambulant verpleegkundige met volledige Dezi-login (`Kies profiel` + Optie 1 URA-mismatch-blokkade), en begeleider-inzage met variant-toggles (*Toggle A: geen BIG-rol in Dezi* en *Toggle B: afgeschermd-melding vs. niets zichtbaar*).
3. **Scenario 3 — Proactieve Zorgplanning (PZP)** (*Open Line Vitaly + Nedap Ons + MijnMitz*): huisarts legt PZP vast (HIS-SSO met optionele ochtend-login replay), wijkverpleegkundige bekijkt PZP en legt eigen afspraken vast in Ons, SEH ziet wijkverpleging eerst niet (met rol-toggle SEH-vpk vs. SEH-arts, *Variant B: "geen reactie"* en *Variant D: losse Vitaly Dezi-login + Optie 1 URA-mismatch-blokkade*), dochter zet toestemming aan in MijnMitz, en SEH herbevraagt met zichtbare wijkverpleging.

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
- **Presentatiebalk (onderaan):** standaard verborgen — beweeg de muis naar de onderrand om de balk te openen (of druk op `P` om vast te zetten). Bevat scenariokeuze, `‹ Vorige` / `Volgende ›`, stapknoppen, contextuele variant-toggles (waaronder in stap `2.1` de schakelaar **`Mitz-route`**: *Eigen telefoon (cutscene)* vs. *Samen naar MijnMitz (XIS)*), `Presentatiehulp`, `GF Viewer` en `Reset` (zet alleen het huidige scenario terug; de andere twee scenario's blijven behouden).
- **Presentatiehulp (`H`):** standaard uit zodat EPD/ECD-schermen volledig authentiek blijven. Zet aan (of open met `?help=1`) voor een loszwevende, niet-EPD balk met korte stapinstructie en door-klikknoppen.
- **Klik-hulp (paarse overlay):** klik op een niet-klikbaar deel van het scherm of een modal om alle actieve klikbare knoppen kort paars te laten oplichten.
- **GF Viewer (rechterzijde):** standaard ingeklapt tijdens het verhaal; open met één klik op het tabblad **`GF Viewer`** rechts (of druk op `G`). Toont de 4 landelijke generieke functies (*Authenticatie*, *Lokalisatie*, *Adressering*, *Toestemming*) bovenin met bewegende pijlen/pakketten, en *Autorisatie (aan de bron)* op het bronblok. Met **`Langzaam (5s)`** (`S`) speelt elk verzoek opeenvolgend in 5 seconden af met live stap-uitleg per lijn. Schakel tussen **Functioneel** (helder Nederlands) en **Technisch** (`NVI + PRS`, `LRZa / mCSD`, FHIR/OIDC/XACML-verzoeken met geredigeerde BSN's).
- **Directe deeplinks:** open elke stap of subweergave direct via queryparameters, bijvoorbeeld `?step=1.1&view=digid`, `?step=2.1&view=mitz`, `?step=2.1&mitzmode=samen&view=mitz`, `?step=2.4&view=fetched&gf=1&slow=1` of `?step=3.1&tab=grenzen&help=1`.
- **Sneltoetsen:** `←` / `→` (vorige/volgende stap), `G` (GF Viewer open/dicht), `S` (GF Viewer langzaam 5s aan/uit), `H` (Presentatiehulp aan/uit), `P` (presentatiebalk vastzetten), `R` (huidig scenario resetten), `Esc` (dialoog sluiten). Sneltoetsen worden genegeerd bij geopende dialogen, in invoervelden en bij toetscombinaties met `Cmd`/`Ctrl`/`Alt`.

> **Let op:** Alle patiënten, zorgverleners, BSN's, URA's en schermen zijn volledig gesimuleerd met fictieve gegevens. Open aannames (zoals Dezi-schermen, niet-BIG rolcodes, Dezi-SSO en NVI-weergave bij ontbrekende toestemming) zijn expliciet gemarkeerd in de GF Viewer.
