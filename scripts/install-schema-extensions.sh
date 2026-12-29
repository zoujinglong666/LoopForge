#!/usr/bin/env bash
# Bring the Compose database up to what this release reads but gorm
# AutoMigrate cannot create: the generated columns from migration 001, the
# INSERT IGNORE starter catalog, the 「发起 MR」 node of the built-in code delivery
# LOOPs from migration 033, the MR roles' Git credential instructions from
# migration 038, the built-in LOOP terminology from migration 043, and the
# product LOOP review's rework target from migration 044, the code delivery
# LOOPs' review/test rework targets from migration 058, the minimal ZenTao
# Bug fix LOOP from migration 059, its human approval gate from migration 060,
# its edit-scope gate from migration 061, its fast-prompt tuning from 062,
# the minimal requirement implementation LOOP from migration 063, its
# workspace requirement-snapshot instruction from migration 064, and the
# frontend preview/browser acceptance contract from migration 065.
# The installer and `./start.sh pull` replay these steps
# after the platform is healthy.
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/docker-access.sh

if ! bash scripts/install-observability-schema.sh; then
  printf '\n✗ Could not add the generated columns run details need.\n' >&2
  printf '  Run migrations/001_run_obs_generated_columns.sql against the LoopForge database, then retry.\n' >&2
  exit 1
fi
cat migrations/seed/*.sql \
  migrations/033_generic_sop_mr_node.sql \
  migrations/038_generic_sop_host_credentials.sql \
  migrations/043_loop_terminology.sql \
  migrations/044_product_delivery_review_rework.sql \
  migrations/058_loop_review_reject_targets.sql \
  migrations/059_public_quick_issue_fix.sql \
  migrations/060_public_quick_issue_fix_accept_approval.sql \
  migrations/061_public_quick_issue_fix_edit_scope.sql \
  migrations/062_public_quick_issue_fix_fast_prompts.sql \
  migrations/063_requirement_quick_template.sql \
  migrations/064_requirement_quick_snapshot_file.sql \
  migrations/065_public_frontend_browser_acceptance.sql \
  | docker_access compose exec -T mysql sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysql -u loopforge loopforge'
