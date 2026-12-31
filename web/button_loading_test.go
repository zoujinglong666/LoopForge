package web

import (
	"os/exec"
	"testing"
)

func TestButtonLoadingGuardsPreventDuplicateActions(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	script := `
const assert = require('node:assert/strict');
const code = require('node:fs').readFileSync('` + appBundlePath(t) + `', 'utf8');
eval(code.slice(code.indexOf('function beginButtonLoading('), code.indexOf('let apiInflight=')));
function fakeButton(){
  const classes = new Set();
  const attrs = {};
  return {
    dataset:{}, disabled:false, isConnected:true,
    classList:{add:c=>classes.add(c),remove:c=>classes.delete(c),contains:c=>classes.has(c)},
    setAttribute:(k,v)=>{attrs[k]=v}, removeAttribute:k=>{delete attrs[k]},
    attrs, classes,
  };
}
(async () => {
  const button = fakeButton();
  let calls = 0, resolveFirst;
  button.onclick = () => { calls++; return new Promise(r => { resolveFirst = r; }); };
  wrapButtonLoading(button);
  button.onclick();
  assert.equal(calls, 1);
  assert.equal(button.dataset.loadingBusy, '1');
  assert.equal(button.classes.has('is-loading'), true);
  assert.equal(button.attrs['aria-busy'], 'true');
  button.onclick();
  assert.equal(calls, 1, 'second click is ignored while loading');
  resolveFirst();
  await Promise.resolve();
  await Promise.resolve();
  assert.equal(button.dataset.loadingBusy, undefined);
  assert.equal(button.classes.has('is-loading'), false);
  button.onclick();
  assert.equal(calls, 2, 'button can be clicked again after completion');

  const field = fakeButton();
  const form = { dataset:{}, querySelector: () => field, onsubmit: null };
  let submits = 0, resolveSubmit;
  form.onsubmit = event => { event.preventDefault(); submits++; return new Promise(r => { resolveSubmit = r; }); };
  wrapFormLoading(form);
  form.onsubmit({preventDefault(){}});
  assert.equal(submits, 1);
  assert.equal(form.dataset.loadingBusy, '1');
  assert.equal(field.classes.has('is-loading'), true);
  form.onsubmit({preventDefault(){}});
  assert.equal(submits, 1, 'duplicate form submit is ignored while saving');
  resolveSubmit();
  await Promise.resolve();
  await Promise.resolve();
  assert.equal(form.dataset.loadingBusy, undefined);
  assert.equal(field.classes.has('is-loading'), false);

  // Synchronous handlers release the loading state immediately.
  const syncButton = fakeButton();
  let syncCalls = 0;
  syncButton.onclick = () => { syncCalls++; };
  wrapButtonLoading(syncButton);
  syncButton.onclick();
  assert.equal(syncCalls, 1);
  assert.equal(syncButton.dataset.loadingBusy, undefined);
  assert.equal(syncButton.classes.has('is-loading'), false);
})().catch(error => { console.error(error); process.exit(1); });
`
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("button loading guards failed: %v\n%s", err, out)
	}
}
