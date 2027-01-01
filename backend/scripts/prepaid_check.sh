#!/usr/bin/env bash
# End-to-end check of pay-first QR orders (see prepaid_check.mjs).
exec node "$(dirname "$0")/prepaid_check.mjs"
