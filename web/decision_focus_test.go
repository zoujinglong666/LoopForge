package web

import (
	"os/exec"
	"testing"
)

func TestHydrationCacheDedupesAndInvalidates(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	script := `
const assert = require('node:assert/strict');
const code = require('node:fs').readFileSync('` + appBundlePath(t) + `', 'utf8');
eval(code.slice(code.indexOf('const lfHydrationCache='), code.indexOf('async function loadBrowserQA(')));
(async () => {
  let calls = 0;
  const loader = async () => { calls++; return { value: calls }; };
  const [a, b] = await Promise.all([
    cachedHydration('comments:run-a', 10000, loader),
    cachedHydration('comments:run-a', 10000, loader),
  ]);
  assert.equal(calls, 1, 'concurrent hydration calls share one request');
  assert.deepEqual(a, b);
  await cachedHydration('comments:run-a', 10000, loader);
  assert.equal(calls, 1, 'cache hit avoids a second request');
  invalidateHydration('run-a');
  await cachedHydration('comments:run-a', 10000, loader);
  assert.equal(calls, 2, 'invalidation forces a refresh');
  await cachedHydration('comments:run-b', 10000, loader);
  assert.equal(calls, 3);
  invalidateHydration('run-a');
  await cachedHydration('comments:run-b', 10000, loader);
  assert.equal(calls, 3, 'other runs stay cached');
  let failedCalls = 0;
  const failing = async () => { failedCalls++; throw new Error('gone'); };
  await assert.rejects(cachedHydration('diff:run-a', 10000, failing));
  await assert.rejects(cachedHydration('diff:run-a', 10000, failing));
  assert.equal(failedCalls, 1, 'recent failures are cached briefly to avoid re-requesting');
})().catch(error => { console.error(error); process.exit(1); });
`
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("hydration cache failed: %v\n%s", err, out)
	}
}

func TestDecisionFocusGroupsRisksDiffAndPreview(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	script := `
const assert = require('node:assert/strict');
const code = require('node:fs').readFileSync('` + appBundlePath(t) + `', 'utf8');
const escapeHTML = value => String(value??'').replace(/[&<>'"]/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;',"'":'&#39;','"':'&quot;'}[c]));
const lfT = zh => zh;
eval(code.slice(code.indexOf('function decisionBuildJobsOf('), code.indexOf('function humanDecisionPanelHTML(')));
eval(code.slice(code.indexOf('function diffFocusMeta('), code.indexOf('function bindArtifactDiffPanel(')));
assert.equal(diffFocusMeta('src/auth/session.ts').id, 'risk');
assert.equal(diffFocusMeta('package.json').id, 'config');
assert.equal(diffFocusMeta('src/pages/Home.tsx').id, 'code');
assert.equal(diffFocusMeta('tests/cart.spec.ts').id, 'test');
assert.equal(diffFocusMeta('README.md').id, 'docs');
const bar = diffFocusBarHTML([{path:'src/auth/session.ts'},{path:'src/pages/Home.tsx'},{path:'package.json'}]);
assert.match(bar, /data-diff-focus="risk"/);
assert.match(bar, /高风险 1/);
assert.match(bar, /配置与依赖 1/);
const nr = {status:'waiting_approval', browserVerification:{qaStatus:'failed', qaReport:{checks:[{status:'failed', name:'console check', detail:'boom'}], screenshots:[{visual:'changed', label:'home', diffPercent:7.5}]}}, gateResult:{findings:[{title:'登录回归', evidence:'session cookie missing'}]}};
const run = {id:'run-1', repositories:[{name:'repo'}], buildJobs:[{status:'failed', failureKind:'dependency', error:'npm ERR! ERESOLVE'}]};
const items = decisionRiskItems(run, nr);
assert.ok(items.some(i => /console check/.test(i.text)));
assert.ok(items.some(i => /截图与基线有差异/.test(i.text)));
assert.ok(items.some(i => /登录回归/.test(i.text)));
assert.ok(items.some(i => /构建失败：依赖问题/.test(i.text)));
const html = decisionFocusSectionHTML('run-1','gate',nr,{id:'gate'},run,{title:'等待人工确认',question:'<div class="approval-question">需要你确认</div>',actions:'<button data-approve="run-1">确认通过</button>'});
assert.match(html, /data-decision-focus/);
assert.match(html, /当前决策/);
assert.match(html, /风险点/);
assert.match(html, /Diff 重点/);
assert.match(html, /预览效果/);
assert.ok(html.indexOf('data-approve') < html.length);
assert.ok(html.indexOf('需要你确认') < html.indexOf('data-decision-risks'));
`
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("decision focus layout failed: %v\n%s", err, out)
	}
}
