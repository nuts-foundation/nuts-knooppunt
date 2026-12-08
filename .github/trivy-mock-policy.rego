# Ignore policy for the seed and mock images in the image scan
# (.github/workflows/image-scan.yaml). Those images stand in for external
# services and are not maintained like our own, so a finding is dropped when
# its CVSS vectors rule out that an anonymous attacker could use it over the
# network to run code, bypass authentication, or read or change the service's
# data. That is: it has CVSS v3 or v4 vectors, all of them complete and valid,
# and none combines network access, no privileges, no user interaction, and high
# impact on confidentiality or integrity. Anything else is kept, including
# findings without a usable vector. This is a heuristic on CVSS data, not a
# check of the mock itself.
package trivy

import rego.v1

default ignore := false

ignore if {
	count(vectors) > 0
	every vector in vectors {
		valid(vector)
	}
	not remote_takeover
}

vectors contains {"version": 3, "string": vector} if {
	some source
	vector := input.CVSS[source].V3Vector
	vector != ""
}

vectors contains {"version": 4, "string": vector} if {
	some source
	vector := input.CVSS[source].V40Vector
	vector != ""
}

# Confidentiality and integrity: v3 has C and I, v4 has VC and VI for the
# vulnerable system and SC and SI for the systems behind it.
impact_metrics := {3: ["C", "I"], 4: ["VC", "VI", "SC", "SI"]}

user_interaction_values := {3: {"N", "R"}, 4: {"N", "P", "A"}}

remote_takeover if {
	some vector in vectors
	metric(vector.string, "AV") == "N"
	metric(vector.string, "PR") == "N"
	metric(vector.string, "UI") == "N"
	some name in impact_metrics[vector.version]
	metric(vector.string, name) == "H"
}

valid(vector) if {
	metric(vector.string, "AV") in {"N", "A", "L", "P"}
	metric(vector.string, "PR") in {"N", "L", "H"}
	metric(vector.string, "UI") in user_interaction_values[vector.version]
	every name in impact_metrics[vector.version] {
		metric(vector.string, name) in {"N", "L", "H"}
	}
}

metric(vector, name) := value if {
	some part in split(vector, "/")
	pair := split(part, ":")
	pair[0] == name
	value := pair[1]
}
