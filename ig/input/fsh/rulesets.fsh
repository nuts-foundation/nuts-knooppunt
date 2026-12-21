// Rule sets shared by the CapabilityStatements. Every interaction and search parameter carries the
// capabilitystatement-expectation extension (SHALL or SHOULD); its documentation names the requirement IDs
// of the IG pages, which hold what a CapabilityStatement can't express.

RuleSet: RequirementsStatement(name, title, description)
* name = "{name}"
* title = "{title}"
* status = #draft
* experimental = false
* date = "2026-11-27"
* publisher = "Stichting Nuts"
* contact[+].telecom[+].system = #url
* contact[=].telecom[=].value = "https://github.com/nuts-foundation/nuts-knooppunt"
* description = "{description}"
* jurisdiction = urn:iso:std:iso:3166#NL "Netherlands"
* kind = #requirements
* fhirVersion = #4.0.1
* format[+] = #json
* rest[+].mode = #server

RuleSet: Expectation(level)
* extension[+].url = "http://hl7.org/fhir/StructureDefinition/capabilitystatement-expectation"
* extension[=].valueCode = #{level}

RuleSet: SystemInteraction(level, code, documentation)
* rest[0].interaction[+].code = #{code}
* rest[0].interaction[=].extension[+].url = "http://hl7.org/fhir/StructureDefinition/capabilitystatement-expectation"
* rest[0].interaction[=].extension[=].valueCode = #{level}
* rest[0].interaction[=].documentation = "{documentation}"

// Used under a rest[0].resource[n] path context.
RuleSet: Interaction(level, code, documentation)
* interaction[+].code = #{code}
* interaction[=].extension[+].url = "http://hl7.org/fhir/StructureDefinition/capabilitystatement-expectation"
* interaction[=].extension[=].valueCode = #{level}
* interaction[=].documentation = "{documentation}"

// Used under a rest[0].resource[n] path context.
RuleSet: SearchParam(level, name, definition, type, documentation)
* searchParam[+].name = "{name}"
* searchParam[=].definition = "{definition}"
* searchParam[=].type = #{type}
* searchParam[=].extension[+].url = "http://hl7.org/fhir/StructureDefinition/capabilitystatement-expectation"
* searchParam[=].extension[=].valueCode = #{level}
* searchParam[=].documentation = "{documentation}"
