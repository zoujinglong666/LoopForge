package web

import (
	"os/exec"
	"testing"
)

func TestZentaoViewRefreshesOnEveryEntry(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	script := `
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const code = fs.readFileSync('app/zentao.js', 'utf8');
const calls = [];
const refreshBtn = {
  dataset:{}, disabled:false, isConnected:true,
  classList:{add(){},remove(){}}, setAttribute(){}, removeAttribute(){},
};
const document = {
  getElementById: id => id === 'ztRefresh' ? refreshBtn : null,
  addEventListener(){},
};
const window = {};
const sandbox = {
  window, document, console, URLSearchParams, Promise,
  setTimeout, clearTimeout, setInterval, clearInterval,
  toast(){},
  beginButtonLoading(){ return ()=>{} },
  wrapButtonLoading(){},
  api: async path => { calls.push(path); if (path === '/api/zentao/settings') return {configured:true, account:'me', productId:'7'}; if (path === '/api/zentao/products') return [{id:'7', name:'P7'}]; if (String(path).startsWith('/api/zentao/bugs?')) return {items:[]}; if (path === '/api/zentao/automation') return {}; if (path === '/api/zentao/users') return []; return []; },
};
vm.runInNewContext(code, sandbox);
(async () => {
  await sandbox.window.loadZentaoView();
  await sandbox.window.loadZentaoView();
  const bugs = calls.filter(path => String(path).startsWith('/api/zentao/bugs?'));
  const settings = calls.filter(path => path === '/api/zentao/settings');
  assert.equal(settings.length, 2, 'entering the view refreshes settings each time');
  assert.equal(bugs.length, 2, 'entering the view refreshes the Bug list each time');
})().catch(error => { console.error(error); process.exit(1); });
`
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("zentao refresh on entry failed: %v\n%s", err, out)
	}
}
