#!/usr/bin/env bash
# Builds the Knooppunt FHIR server requirements IG (ig/): SUSHI, then the HL7 IG Publisher, in the
# hl7fhir/ig-publisher-base image (the image CI uses, .github/workflows/ig.yaml). The result is in
# ig/output/; open ig/output/index.html.
#
#   scripts/build-ig.sh            build the IG
#   scripts/build-ig.sh -tx n/a    extra arguments go to the IG Publisher (here: no terminology server)
#
# The script lives outside ig/ because the IG Publisher refuses scripts in the IG's root folder.
#
# Environment:
#   IG_PUBLISHER_IMAGE     the image (default hl7fhir/ig-publisher-base:latest)
#   IG_PUBLISHER_VERSION   the IG Publisher release to download (default 3.0.8; "latest" for the newest)
#   FHIR_PACKAGE_CACHE     the FHIR package cache to mount (default ~/.fhir), so packages are downloaded once
#   IG_BUILD_LOCAL=1       run sushi and java from the PATH instead of the image
set -euo pipefail
cd "$(dirname "$0")/../ig"

image="${IG_PUBLISHER_IMAGE:-hl7fhir/ig-publisher-base:latest}"
version="${IG_PUBLISHER_VERSION:-3.0.8}"
cache="${FHIR_PACKAGE_CACHE:-$HOME/.fhir}"

mkdir -p input-cache "$cache"
# An input-cache/publisher.jar of another version is used as it is: delete it to switch versions.
if [ ! -f input-cache/publisher.jar ]; then
  if [ "$version" = latest ]; then
    url=https://github.com/HL7/fhir-ig-publisher/releases/latest/download/publisher.jar
  else
    url="https://github.com/HL7/fhir-ig-publisher/releases/download/$version/publisher.jar"
  fi
  echo "Downloading the IG Publisher ($version)..."
  curl -fsSL --retry 3 -o input-cache/publisher.jar "$url"
fi

# The IG Publisher exits 0 even when its QA report has errors; check_qa fails the build on them.
check_qa() {
  local qa=output/qa.json
  if [ ! -f "$qa" ]; then
    echo "No $qa: the IG Publisher did not finish" >&2
    return 1
  fi
  local errors
  errors=$(sed -n 's/.*"errs" *: *\([0-9]*\).*/\1/p' "$qa" | head -n1)
  echo "IG Publisher QA: ${errors:-?} error(s), see output/qa.html"
  [ "${errors:-1}" = 0 ]
}

if [ "${IG_BUILD_LOCAL:-}" = 1 ]; then
  sushi .
  java -jar input-cache/publisher.jar -ig . -trust-template fhir.base.template "$@"
  check_qa
  exit
fi

# The image's entrypoint runs the command as its user "publisher", with the uid and gid of the owner of the
# working directory, so the output belongs to you. It installs the latest SUSHI on every run.
docker run --rm \
  -v "$cache":/home/publisher/.fhir \
  -v "$PWD":/home/publisher/ig -w /home/publisher/ig \
  "$image" \
  bash -c 'sushi . && java -jar input-cache/publisher.jar -ig . -trust-template fhir.base.template "$@"' publisher "$@"
check_qa
