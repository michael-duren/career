#!/usr/bin/env bash
# Regenerates the feature guide's screenshots (docs/images/features/, used by docs/features.md) against the
# visual fixture (tests/visual/workspace.json), with the same throwaway server and Playwright image as the
# visual suite. Extra arguments go to Playwright, e.g. `-g napkin` for only the Napkin shots.
set -euo pipefail
cd "$(dirname "$0")/.."
VISUAL_CONFIG=playwright.screenshots.config.ts exec bash scripts/visual-tests.sh "$@"
