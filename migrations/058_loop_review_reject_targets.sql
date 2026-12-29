-- 058: restore rework routing on review/test nodes of the public delivery LOOPs.
--
-- These templates shipped review/test nodes without a rejectTo target, so an
-- agent that submitted the "rework" (REJECT) gate decision was told rework was
-- unavailable and had to submit a terminal fail instead. Give review and test
-- an explicit implement target with a bounded rework budget.
--
-- Only repair untouched stock nodes: operator-edited targets or non-zero
-- rework budgets are left alone, matching 044's behavior for product delivery.

UPDATE generic_templates
SET payload = JSON_SET(payload,
      '$.Workflow.nodes[3].rejectTo', 'implement',
      '$.Workflow.nodes[3].maxReworks', 2),
    updated_at = UTC_TIMESTAMP()
WHERE id IN ('generic-backend-delivery', 'generic-frontend-delivery', 'issue-fix-production')
  AND JSON_UNQUOTE(JSON_EXTRACT(payload, '$.Workflow.nodes[3].id')) = 'review'
  AND JSON_UNQUOTE(JSON_EXTRACT(payload, '$.Workflow.nodes[3].agentId')) = CONCAT(id, '-review')
  AND (JSON_EXTRACT(payload, '$.Workflow.nodes[3].rejectTo') IS NULL
       OR JSON_UNQUOTE(JSON_EXTRACT(payload, '$.Workflow.nodes[3].rejectTo')) = '')
  AND (JSON_EXTRACT(payload, '$.Workflow.nodes[3].maxReworks') IS NULL
       OR JSON_EXTRACT(payload, '$.Workflow.nodes[3].maxReworks') = 0)
  AND JSON_CONTAINS(payload, '{"id": "implement"}', '$.Workflow.nodes')
  AND JSON_CONTAINS(payload, '{"source": "implement", "target": "review"}', '$.Workflow.edges');

UPDATE generic_templates
SET payload = JSON_SET(payload,
      '$.Workflow.nodes[4].rejectTo', 'implement',
      '$.Workflow.nodes[4].maxReworks', 2),
    updated_at = UTC_TIMESTAMP()
WHERE id IN ('generic-backend-delivery', 'generic-frontend-delivery', 'issue-fix-production')
  AND JSON_UNQUOTE(JSON_EXTRACT(payload, '$.Workflow.nodes[4].id')) = 'test'
  AND JSON_UNQUOTE(JSON_EXTRACT(payload, '$.Workflow.nodes[4].agentId')) = CONCAT(id, '-test')
  AND (JSON_EXTRACT(payload, '$.Workflow.nodes[4].rejectTo') IS NULL
       OR JSON_UNQUOTE(JSON_EXTRACT(payload, '$.Workflow.nodes[4].rejectTo')) = '')
  AND (JSON_EXTRACT(payload, '$.Workflow.nodes[4].maxReworks') IS NULL
       OR JSON_EXTRACT(payload, '$.Workflow.nodes[4].maxReworks') = 0)
  AND JSON_CONTAINS(payload, '{"id": "implement"}', '$.Workflow.nodes')
  AND JSON_CONTAINS(payload, '{"source": "review", "target": "test"}', '$.Workflow.edges');
