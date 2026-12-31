// ================= 待办验收 =================
function waitingNodeId(run){return run.status==='queued'?undefined:Object.keys(run.nodes||{}).find(id=>run.nodes[id]?.status==='waiting_approval')}
function turnsExhausted(nr){
  if(nr?.recoveryState)return nr.recoveryState==='retry_decision_required';
  return /max turns|轮次用尽|是否重试/i.test(`${nr?.error||''} ${nr?.activity||''}`);
}
function humanContextFieldHTML(question=false){
  const label=question?lfT('你的答复（可选）','Your answer (optional)'):lfT('给后续步骤的说明（可选）','Notes for the next steps (optional)');
  const placeholder=question?lfT('逐项回答上面的问题，可附约束或验收标准','Answer the items above and include any constraints or acceptance criteria'):lfT('例如：补齐性能数据后再继续','Example: add the performance data before continuing');
  return `<label class="human-context-field"><span class="human-context-label" data-i18n-data>${escapeHTML(label)}</span><textarea data-human-context rows="3" data-i18n-data-attrs="placeholder" placeholder="${escapeHTML(placeholder)}"></textarea></label>`;
}
function readHumanContext(fromEl){
  const root=fromEl?.closest?.('[data-human-context-root], .approval-callout, .ap-card, .issue-outcome, .node-inspector, .human-decision');
  return String(root?.querySelector?.('[data-human-context]')?.value||'').trim();
}
function withHumanContext(payload){
  const context=String(payload?.context||'').trim();
  if(!context)return payload;
  const reason=String(payload.reason||'').trim();
  return {...payload, context, reason:reason?`${reason}\n\n人工补充上下文：\n${context}`:context};
}
// Frontend projects must be opened and accepted in a browser before a human
// approval gate can pass. The server enforces the same gate; these helpers
// mirror its attempt/rework binding for the UI.
function browserVerificationMatches(bv,nr){
  return !!bv&&Number(bv.attempt||0)===Number(nr?.attempt||0)&&Number(bv.reworkCount||0)===Number(nr?.reworkCount||0);
}
function browserAcceptanceOpened(bv,nr){
  return !!bv&&browserVerificationMatches(bv,nr)&&!!bv.openedAt;
}
function browserAcceptanceConfirmed(bv,nr){
  return browserAcceptanceOpened(bv,nr)&&!!bv.confirmedAt;
}
function browserAcceptancePending(run,nodeId,nr){
  const bv=nr?.browserVerification;
  if(!bv||!bv.required)return false;
  return !browserAcceptanceConfirmed(bv,nr);
}
function browserEvidenceLabel(evidence){
  const raw=String(evidence||'').trim();
  const labels={
    'preview pending':'前端预览等待归档',
    'preview archiving':'前端预览正在归档，归档完成后即可打开',
    'preview ready':'前端预览已归档就绪',
    'preview failed':'前端预览归档失败，可在预览面板重试',
  };
  return labels[raw]||raw;
}
function browserAcceptanceRelevant(run,nodeId,nr){
  const bv=nr?.browserVerification;
  if(bv)return !!bv.required;
  const pv=run?.workflowSnapshot?.preview;
  return !!(pv&&pv.enabled);
}
function requirementDocsSnapshotHTML(run,{open=false}={}){
  const req=run?.requirement||{};
  const markdown=String(req.markdown||'').trim();
  if(!markdown)return '';
  const docs=Array.isArray(req.documents)?req.documents:[];
  const meta=[String(req.title||'').trim(),String(req.period||'').trim(),...docs.map(d=>`${d.categoryPath?`${d.categoryPath}/`:''}${d.title} v${d.version}`)].filter(Boolean);
  const label=meta.length?lfT(`查看需求文档（${meta.join(' · ')}）`,`View requirement document (${meta.join(' · ')})`):lfT('查看需求文档','View requirement document');
  const rendered=typeof renderRequirementMarkdown==='function'?renderRequirementMarkdown(markdown):`<pre>${escapeHTML(markdown)}</pre>`;
  return `<details class="req-doc-snapshot"${open?' open':''}><summary data-i18n-data>${escapeHTML(label)}</summary><div class="markdown-body req-doc-snapshot-body" data-req-doc-markdown>${rendered}</div></details>`;
}
function browserQAStatusLabel(status){
  return {pending:'等待自动验收',running:'自动验收中',passed:'自动验收通过',failed:'自动验收未通过',unavailable:'自动验收不可用'}[String(status||'').toLowerCase()]||'等待自动验收';
}
function browserQACheckStatusLabel(status){
  return {passed:'通过',failed:'失败',warning:'警告',skipped:'跳过'}[String(status||'').toLowerCase()]||status||'通过';
}
function browserAcceptanceQAReady(bv){
  const qa=String(bv?.qaStatus||'').trim().toLowerCase();
  return !qa||qa==='passed';
}
function browserAcceptancePanelHTML(runId,nodeId,nr,run){
  if(!runId||!nodeId||nr?.status!=='waiting_approval')return '';
  if(!browserAcceptanceRelevant(run,nodeId,nr))return '';
  const bv=nr?.browserVerification;
  if(bv&&!bv.required)return '';
  const opened=browserAcceptanceOpened(bv,nr),confirmed=browserAcceptanceConfirmed(bv,nr);
  const qaStatus=String(bv?.qaStatus||'').trim().toLowerCase();
  const qaReady=browserAcceptanceQAReady(bv);
  const qaKnown=!!qaStatus;
  const qaTerminal=['passed','failed','unavailable'].includes(qaStatus);
  const evidence=String(bv?.evidence||'').trim();
  const openedBy=String(bv?.openedByName||'').trim();
  const confirmedBy=String(bv?.confirmedByName||'').trim();
  const formatTime=at=>{const d=new Date(at||'');return Number.isNaN(d.getTime())?'':d.toLocaleString('zh-CN',{hour12:false})};
  const statusText=confirmed
    ?lfT(`自动验收已通过，人工验收已确认：${openedBy||'成员'} 打开，${confirmedBy||'成员'} 确认（${formatTime(bv?.confirmedAt)}）。`,`Automatic checks passed and browser acceptance was confirmed by ${confirmedBy||'a member'} (${formatTime(bv?.confirmedAt)}).`)
    :!opened&&qaStatus==='running'
    ?lfT('自动验收正在运行：页面加载、静态资源、控制台、接口、关键路由与多视口截图。完成后打开预览人工确认。','Automatic checks are running for page load, assets, console, APIs, routes and multi-viewport screenshots. Open the preview to confirm after they finish.')
    :!opened&&qaStatus==='failed'
    ?lfT('自动验收未通过。先查看下方报告和回放，修复后重跑自动验收，再打开预览人工确认。','Automatic checks failed. Review the report and replay below, fix the issues, rerun the checks, then open the preview to confirm.')
    :!opened&&qaStatus==='unavailable'
    ?lfT('未检测到可用的自动验收浏览器，无法执行自动门禁。配置 Chromium 后重试。','No browser is available for automatic acceptance. Configure Chromium and retry.')
    :!opened&&qaStatus==='passed'
    ?lfT('自动验收已通过。打开前端预览核对页面后完成人工确认。','Automatic checks passed. Open the preview to review the pages, then confirm manually.')
    :!opened&&qaStatus==='pending'
    ?lfT('自动验收已排队，预览就绪后会自动开始。','Automatic checks are queued and will start as soon as the preview is ready.')
    :opened&&qaStatus==='failed'
    ?lfT('自动冒烟或截图回归未通过。请查看下方失败项，修复后重跑自动验收，再人工确认。','Automatic smoke or visual regression checks failed. Review the failures below, fix them, rerun the checks, then confirm manually.')
    :opened&&qaStatus==='unavailable'
    ?lfT('未检测到可用的自动验收浏览器，无法执行自动门禁。配置 Chromium 后重试。','No browser is available for automatic acceptance. Configure Chromium and retry.')
    :opened&&!qaReady
    ?lfT('正在自动检查页面加载、静态资源、控制台、接口、路由与多视口截图，完成后才能人工确认。','Running automatic checks for page load, assets, console, APIs, routes and multi-viewport screenshots. Manual confirmation unlocks after they pass.')
    :opened&&qaReady
    ?lfT('自动冒烟、控制台/接口和多视口截图检查已通过。请检查预览后完成人工确认。','Automatic smoke, console/API and multi-viewport visual checks passed. Review the preview and confirm manually.')
    :opened
    ?lfT('已打开前端预览，等待自动验收开始。','The frontend preview is open; waiting for automatic checks to start.')
    :lfT('前端项目先执行自动冒烟、资源/接口/控制台检查和多视口截图回归，再人工最终确认。','For frontend projects, run automatic smoke, asset/API/console checks and multi-viewport visual regression before human final confirmation.');
  const openLabel=opened?lfT('重新打开前端预览','Reopen frontend preview'):lfT('打开浏览器验收（前端预览）','Open browser acceptance (frontend preview)');
  const badge=confirmed?lfT('验收已确认','Acceptance confirmed'):qaKnown?browserQAStatusLabel(qaStatus):opened?lfT('已打开预览','Preview open'):lfT('需要浏览器验收','Browser acceptance required');
  const openBtn=`<button type="button" class="button ghost small" data-browser-open="${escapeHTML(runId)}" data-node="${escapeHTML(nodeId)}">${escapeHTML(openLabel)}</button>`;
  const confirmDisabled=!opened||!qaReady;
  const confirmTitle=!opened?'先打开前端预览':(!qaReady?'等待自动验收通过后才能确认':'确认已完成人工检查');
  const confirmBtn=opened&&!confirmed?`<button type="button" class="button primary small" data-browser-confirm="${escapeHTML(runId)}" data-node="${escapeHTML(nodeId)}"${confirmDisabled?' disabled':''} title="${escapeHTML(confirmTitle)}">${escapeHTML(lfT('确认浏览器验收并继续下游','Confirm browser acceptance and continue'))}</button>`:'';
  const replayBtn=(opened||qaTerminal)&&qaKnown?`<button type="button" class="button ghost small" data-browser-qa-replay="${escapeHTML(runId)}" data-node="${escapeHTML(nodeId)}">${escapeHTML(lfT('回放验收过程','Replay acceptance'))}</button>`:'';
  const retryBtn=['failed','unavailable'].includes(qaStatus)?`<button type="button" class="button ghost small" data-browser-qa-retry="${escapeHTML(runId)}" data-node="${escapeHTML(nodeId)}">${escapeHTML(lfT('重跑自动验收','Rerun automatic checks'))}</button>`:'';
  const qaBox=qaKnown?`<div class="browser-qa-panel" data-browser-qa-run="${escapeHTML(runId)}" data-browser-qa-node="${escapeHTML(nodeId)}" hidden></div>`:'';
  return `<div class="browser-acceptance ${confirmed?'is-confirmed':qaStatus==='failed'?'is-failed':opened?'is-opened':'is-pending'}" data-browser-acceptance><div class="browser-acceptance-head"><span class="browser-acceptance-badge">${escapeHTML(badge)}</span>${evidence?`<span class="browser-acceptance-evidence" data-i18n-data>${escapeHTML(lfT('检测到前端工程：','Frontend detected: '))}${escapeHTML(browserEvidenceLabel(evidence))}</span>`:''}</div><p class="browser-acceptance-text" data-i18n-data>${escapeHTML(statusText)}</p>${qaBox}<div class="browser-acceptance-actions">${openBtn}${confirmBtn}${replayBtn}${retryBtn}</div></div>`;
}
const lfHydrationCache=globalThis.__loopforgeHydrationCache||(globalThis.__loopforgeHydrationCache={});
function cachedHydration(key,ttlMs,loader){
  const now=Date.now();
  const hit=lfHydrationCache[key];
  if(hit&&hit.pending&&now-hit.at<ttlMs)return hit.pending;
  if(hit&&hit.value!==undefined&&now-hit.at<ttlMs)return Promise.resolve(hit.value);
  if(hit&&hit.error&&now-hit.at<ttlMs)return Promise.reject(hit.error);
  const pending=Promise.resolve().then(loader).then(value=>{
    lfHydrationCache[key]={at:Date.now(),value,pending:null};
    return value;
  }).catch(error=>{
    lfHydrationCache[key]={at:Date.now(),value:hit&&hit.value,error,pending:null};
    throw error;
  });
  lfHydrationCache[key]={at:now,value:hit&&hit.value,pending};
  return pending;
}
function invalidateHydration(runId){
  for(const key of Object.keys(lfHydrationCache)){
    if(!runId||key.includes(':'+runId))delete lfHydrationCache[key];
  }
}
async function loadBrowserQA(runId,nodeId){
  if(!runId)return null;
  const query=nodeId?`?nodeId=${encodeURIComponent(nodeId)}`:'';
  return api(`/api/runs/${encodeURIComponent(runId)}/browser-acceptance/qa${query}`,{silent:true});
}
function browserQAStatusTone(status){
  const key=String(status||'').toLowerCase();
  if(key==='passed')return 'passed';
  if(key==='failed')return 'failed';
  if(key==='unavailable')return 'unavailable';
  if(key==='running'||key==='pending')return 'running';
  return 'pending';
}
function renderBrowserQAPanel(box,runId,nodeId,data){
  const report=data?.report||null;
  const verification=data?.browserVerification||cachedRun(runId)?.nodes?.[nodeId]?.browserVerification||null;
  const status=String(report?.status||verification?.qaStatus||'').trim().toLowerCase();
  if(!report&&!status){box.hidden=true;box.innerHTML='';return;}
  box.hidden=false;
  if(!report){
    box.innerHTML=`<div class="bqa-card"><div class="bqa-head"><strong>自动验收</strong><span class="bqa-status is-${browserQAStatusTone(status)}">${escapeHTML(browserQAStatusLabel(status))}</span></div><p class="bqa-empty">${escapeHTML(status==='unavailable'?'未检测到可用的自动验收浏览器，请配置 Chromium 后重跑。':'正在启动无头浏览器执行自动冒烟与多视口截图检查…')}</p></div>`;
    return;
  }
  const checks=Array.isArray(report.checks)?report.checks:[];
  const passed=checks.filter(c=>c.status==='passed').length;
  const failed=checks.filter(c=>c.status==='failed').length;
  const shots=Array.isArray(report.screenshots)?report.screenshots:[];
  const duration=Number(report.durationMs||0)>0?`耗时 ${(Number(report.durationMs)/1000).toFixed(1)}s`:'';
  const checkRows=checks.map(check=>`<li class="bqa-check is-${escapeHTML(check.status||'passed')}"><span class="bqa-check-badge">${escapeHTML(browserQACheckStatusLabel(check.status))}</span><div class="bqa-check-body"><b>${escapeHTML(check.name||check.id||'')}</b>${check.detail?`<small>${escapeHTML(check.detail)}</small>`:''}</div></li>`).join('');
  const shotCards=shots.map(shot=>{
    const key=String(shot.screenshotKey||'');
    if(!key)return '';
    const url=`/api/runs/${encodeURIComponent(runId)}/browser-acceptance/qa/screenshots/${encodeURIComponent(key)}`;
    const visual=String(shot.visualStatus||'baseline');
    const diff=visual==='baseline'?'基线':`Δ ${Number(shot.diffPercent||0).toFixed(2)}%`;
    return `<figure class="bqa-shot is-${escapeHTML(visual)}"><img loading="lazy" src="${escapeHTML(url)}" alt="${escapeHTML(shot.label||shot.name||'验收截图')}" /><figcaption><span>${escapeHTML(shot.label||shot.name||'')}</span><em>${escapeHTML(diff)}</em></figcaption></figure>`;
  }).join('');
  box.innerHTML=`<div class="bqa-card">
    <div class="bqa-head"><div class="bqa-head-main"><strong>自动验收</strong><span class="bqa-status is-${browserQAStatusTone(status)}">${escapeHTML(browserQAStatusLabel(status))}</span></div><span class="bqa-meta">${escapeHTML([duration,report.browserVersion].filter(Boolean).join(' · '))}</span></div>
    ${report.errorText?`<p class="bqa-error">${escapeHTML(report.errorText)}</p>`:''}
    <div class="bqa-summary"><span>${passed} 项通过</span>${failed?`<span class="is-failed">${failed} 项失败</span>`:''}<span>${(report.steps||[]).length} 个回放步骤</span><span>${shots.length} 张截图</span></div>
    <ul class="bqa-checks">${checkRows}</ul>
    ${shotCards?`<div class="bqa-shots">${shotCards}</div>`:''}
  </div>`;
}
const browserQAPollTimers=globalThis.__loopforgeBrowserQAPollers||(globalThis.__loopforgeBrowserQAPollers={});
function ensureBrowserQAPoll(runId,nodeId){
  const key=`${runId}|${nodeId}`;
  if(browserQAPollTimers[key])return;
  let tries=0;
  const tick=async()=>{
    if(document.hidden){
      browserQAPollTimers[key]=setTimeout(tick,2000);
      return;
    }
    const boxes=()=>[...document.querySelectorAll('[data-browser-qa-run]')].filter(box=>box.dataset.browserQaRun===runId&&(!box.dataset.browserQaNode||box.dataset.browserQaNode===nodeId));
    if(!boxes().length){
      delete browserQAPollTimers[key];
      return;
    }
    tries++;
    let data=null;
    try{data=await loadBrowserQA(runId,nodeId)}catch(_){}
    const status=String(data?.report?.status||data?.browserVerification?.qaStatus||'').trim().toLowerCase();
    const terminal=['passed','failed','unavailable'].includes(status);
    if(terminal||tries>=45){
      delete browserQAPollTimers[key];
      try{await refreshRunAfterBrowserAcceptance(runId)}catch(_){}
      return;
    }
    boxes().forEach(box=>renderBrowserQAPanel(box,runId,nodeId,data));
    browserQAPollTimers[key]=setTimeout(tick,2000);
  };
  browserQAPollTimers[key]=setTimeout(tick,1200);
}
async function hydrateBrowserQAPanels(root){
  if(!root||typeof root.querySelectorAll!=='function')return;
  const boxes=[...root.querySelectorAll('[data-browser-qa-run]')];
  await Promise.all(boxes.map(async box=>{
    const runId=box.dataset.browserQaRun,nodeId=box.dataset.browserQaNode;
    if(!runId||!nodeId)return;
    try{
      const data=await cachedHydration(`qa:${runId}:${nodeId}`,4000,()=>loadBrowserQA(runId,nodeId));
      renderBrowserQAPanel(box,runId,nodeId,data);
      const status=String(data?.report?.status||data?.browserVerification?.qaStatus||'').trim().toLowerCase();
      if(['pending','running'].includes(status))ensureBrowserQAPoll(runId,nodeId);
    }catch(_){}
  }));
}
async function retryBrowserAcceptanceQA(runId,nodeId,fromEl){
  if(!runId||!nodeId||fromEl?.disabled)return;
  if(queuedRunActionBlocked(runId))return;
  if(fromEl)fromEl.disabled=true;
  try{
    const payload={nodeId};
    const backendUrl=typeof readPreviewBackend==='function'?readPreviewBackend(runId):'';
    if(backendUrl)payload.backendUrl=backendUrl;
    await api(`/api/runs/${encodeURIComponent(runId)}/browser-acceptance/qa/retry`,{method:'POST',body:JSON.stringify(payload)});
    toast('已开始重跑自动验收','ok');
    await refreshRunAfterBrowserAcceptance(runId);
    ensureBrowserQAPoll(runId,nodeId);
  }catch(error){
    if(fromEl)fromEl.disabled=false;
    toast(error?.message||String(error||'重跑自动验收失败'),'err');
  }
}
async function openBrowserQAReplay(runId,nodeId){
  let data=null;
  try{data=await loadBrowserQA(runId,nodeId)}catch(error){toast(error?.message||'加载验收回放失败','err');return;}
  const report=data?.report;
  const steps=Array.isArray(report?.steps)?report.steps:[];
  const shots=Array.isArray(report?.screenshots)?report.screenshots:[];
  if(!report||(!steps.length&&!shots.length)){toast('暂无可回放的验收过程','info');return;}
  document.querySelector('[data-bqa-replay-overlay]')?.remove();
  const overlay=document.createElement('div');
  overlay.className='bqa-replay-overlay';
  overlay.dataset.bqaReplayOverlay='1';
  overlay.innerHTML=`<div class="bqa-replay-card" role="dialog" aria-modal="true" aria-label="浏览器验收回放">
    <header class="bqa-replay-head"><div><p class="bqa-replay-kicker">浏览器验收回放</p><h3>${escapeHTML(browserQAStatusLabel(report.status))} · ${escapeHTML(report.browserVersion||'自动验收')}</h3></div><button type="button" class="hui-icon-btn" data-bqa-replay-close aria-label="关闭回放">${huiIcon('close')}</button></header>
    <div class="bqa-replay-body">
      <div class="bqa-replay-stage"><div class="bqa-replay-frame"><img data-bqa-replay-image alt="验收截图" /></div><div class="bqa-replay-caption"><span data-bqa-step-index></span><p data-bqa-step-detail></p></div></div>
      <div class="bqa-replay-timeline"><div class="bqa-replay-controls"><button type="button" class="button ghost small" data-bqa-step-prev>上一步</button><button type="button" class="button primary small" data-bqa-play>播放</button><button type="button" class="button ghost small" data-bqa-step-next>下一步</button></div><ol class="bqa-replay-steps" data-bqa-step-list></ol></div>
    </div>
  </div>`;
  document.body.appendChild(overlay);
  const image=overlay.querySelector('[data-bqa-replay-image]');
  const stepIndex=overlay.querySelector('[data-bqa-step-index]');
  const stepDetail=overlay.querySelector('[data-bqa-step-detail]');
  const stepList=overlay.querySelector('[data-bqa-step-list]');
  const playBtn=overlay.querySelector('[data-bqa-play]');
  let idx=0,timer=null;
  const ctx=steps.length?steps:[{phase:'screenshot',action:'验收截图',detail:'',screenshotKey:shots[0]?.screenshotKey||''}];
  const shotLabel=key=>shots.find(s=>s.screenshotKey===key)?.label||'验收截图';
  const shotBefore=i=>{for(let j=i;j>=0;j--){if(ctx[j]?.screenshotKey)return ctx[j].screenshotKey}for(const s of shots){if(s.screenshotKey)return s.screenshotKey}return ''};
  const start=new Date(report.startedAt||'').getTime();
  const fmtOffset=at=>{const t=new Date(at||'').getTime();if(Number.isNaN(t)||Number.isNaN(start))return '';const ms=Math.max(0,t-start);return ms<1000?'0.0s':`${(ms/1000).toFixed(1)}s`};
  const render=()=>{
    const step=ctx[idx]||{};
    const key=step.screenshotKey||shotBefore(idx);
    if(key)image.src=`/api/runs/${encodeURIComponent(runId)}/browser-acceptance/qa/screenshots/${encodeURIComponent(key)}`;else image.removeAttribute('src');
    image.alt=key?shotLabel(key):'当前步骤无截图';
    image.hidden=!key;
    stepIndex.textContent=`${idx+1} / ${ctx.length} · ${fmtOffset(step.at)}`;
    const status=step.status?` · ${browserQACheckStatusLabel(step.status)}`:'';
    stepDetail.textContent=`${step.action||step.phase||''}${status}${step.detail?` — ${step.detail}`:''}`;
    stepList.querySelectorAll('[data-bqa-step]').forEach((li,i)=>li.classList.toggle('is-active',i===idx));
    playBtn.textContent=timer?'暂停':'播放';
  };
  stepList.innerHTML=ctx.map((step,i)=>`<li><button type="button" data-bqa-step="${i}" class="is-${escapeHTML(step.status||'')}"><span>${escapeHTML(fmtOffset(step.at))}</span><b>${escapeHTML(step.action||step.phase||'步骤')}</b><small>${escapeHTML(step.detail||'')}</small></button></li>`).join('');
  stepList.querySelectorAll('[data-bqa-step]').forEach(btn=>btn.onclick=()=>{stop();idx=Number(btn.dataset.bqaStep)||0;render()});
  const stop=()=>{if(timer){clearInterval(timer);timer=null}playBtn.textContent='播放'};
  const move=delta=>{stop();idx=Math.min(Math.max(idx+delta,0),ctx.length-1);render()};
  overlay.querySelector('[data-bqa-step-prev]').onclick=()=>move(-1);
  overlay.querySelector('[data-bqa-step-next]').onclick=()=>move(1);
  playBtn.onclick=()=>{
    if(timer){stop();return}
    if(idx>=ctx.length-1)idx=0;
    render();
    timer=setInterval(()=>{idx++;if(idx>=ctx.length){stop();idx=ctx.length-1;render();return}render()},1100);
    playBtn.textContent='暂停';
  };
  const close=()=>{stop();document.removeEventListener('keydown',onKey);overlay.remove()};
  const onKey=event=>{if(event.key==='Escape')close();else if(event.key==='ArrowLeft')move(-1);else if(event.key==='ArrowRight')move(1)};
  overlay.querySelector('[data-bqa-replay-close]').onclick=close;
  overlay.addEventListener('click',event=>{if(event.target===overlay)close()});
  document.addEventListener('keydown',onKey);
  render();
}
function reworkTarget(node,nodes,workflow){
  const id=String(node?.rejectTo||'').trim();
  if(!id)return null;
  return {id,name:workflowStepDisplayName(workflow,(nodes||[]).find(n=>n.id===id))||id};
}
function queuedRunActionBlocked(runId){if(cachedRun(runId)?.status!=='queued')return false;toast(lfT('运行正在排队，请先取消排队','This run is queued — cancel the queue first'),'err');return true}
function waitingActionButtons(runId,nodeId,nr,node,nodes,run=cachedRun(runId),small=true){
  if(!runAcceptsApproval(run)||nr?.status!=='waiting_approval'||runRecoveryKind(nr))return '';
  const size=small?' small':'';
  if(turnsExhausted(nr))return `<button class="button primary${size}" data-retry-node="${escapeHTML(runId)}" data-node="${escapeHTML(nodeId)}">重试本节点</button><button class="button danger-outline${size}" data-decline-retry="${escapeHTML(runId)}" data-node="${escapeHTML(nodeId)}">不重试</button>`;
  const target=reworkTarget(node,nodes,run?.workflowSnapshot);
  const rework=target?`<button class="button ghost${size}" data-reject="${escapeHTML(runId)}" data-node="${escapeHTML(nodeId)}" data-target="${escapeHTML(target.id)}" data-target-name="${escapeHTML(target.name)}" data-i18n-data>${lfT('退回上游「'+escapeHTML(target.name)+'」并重跑后续','Send back to “'+escapeHTML(target.name)+'” and rerun downstream')}</button>`:'';
  const retryLabel=isScriptWorkflowNode(node)?'重试当前节点':'补充信息，重跑当前节点';
  const browserPending=browserAcceptancePending(run,nodeId,nr);
  const approve=browserPending?'':`<button class="button primary${size}" data-approve="${escapeHTML(runId)}" data-node="${escapeHTML(nodeId)}">确认通过，继续下游</button>`;
  return `${approve}<button class="button ghost${size}" data-retry-node="${escapeHTML(runId)}" data-node="${escapeHTML(nodeId)}">${retryLabel}</button>${rework}`;
}
// approvalWaitReason 说明人工门禁为什么停下：哪些上一步已完成待检查、确认后继续哪一步、
// 不通过打回到哪一步，以及节点配置的「确认要求」。中文与 internal/domain/approval_reason.go、
// chatbot/src/runs.js 同规则同文案；英文界面直接生成英文句子。句子里嵌着 LOOP 名、步骤名
// 和确认要求这些用户数据，渲染时要标 data-i18n-data，不能交给片段翻译拼成中英混排。
function approvalWaitReason(run,nodeId){
  const wf=run?.workflowSnapshot||{},nodes=wf.nodes||[],edges=wf.edges||[];
  const index=nodes.findIndex(n=>n.id===nodeId);
  if(index<0)return '';
  const node=nodes[index],label=id=>workflowStepDisplayName(wf,nodes.find(n=>n.id===id))||id;
  let up=edges.filter(e=>e.target===nodeId&&e.source).map(e=>e.source);
  let down=edges.filter(e=>e.source===nodeId&&e.target).map(e=>e.target);
  if(!edges.length){up=index>0?[nodes[index-1].id]:[];down=index+1<nodes.length?[nodes[index+1].id]:[]}
  up=up.filter(id=>run?.nodes?.[id]?.status==='succeeded');
  const wfName=String(wf.name?workflowDisplayName(wf):'').trim(),instructions=String(node.taskPrompt||'').trim();
  const zhName=id=>`「${label(id)}」`,enName=id=>`“${label(id)}”`;
  let zh=`${wfName?`LOOP「${wfName}」`:'该 LOOP'}在这一步设置了人工门禁`;
  zh+=up.length?`：${up.map(zhName).join('、')}已完成，需要有权限的成员检查结果后确认`:'，需要有权限的成员确认';
  zh+=down.length?`，确认后继续${down.map(zhName).join('、')}`:'，确认后运行结束';
  if(node.rejectTo)zh+=`；不通过可打回到${zhName(node.rejectTo)}重做`;
  zh+='。';
  if(instructions)zh+=`确认要求：${instructions}`;
  const editScope=Array.isArray(run?.executionContext?.editScope)?run.executionContext.editScope.filter(Boolean):[];
  if(editScope.length)zh+=`。允许修改范围：${editScope.join('、')}（范围外修改会被拦截）`;
  const referencePaths=Array.isArray(run?.executionContext?.referencePaths)?run.executionContext.referencePaths.filter(Boolean):[];
  if(referencePaths.length)zh+=`。只读参考代码：${referencePaths.join('、')}（只读挂载，不可修改）`;
  const reqSnap=run?.requirement||{};
  const reqDocs=Array.isArray(reqSnap.documents)?reqSnap.documents:[];
  if(reqSnap.title){
    zh+=`。本次需求：${String(reqSnap.title).trim()}${reqSnap.period?`（${reqSnap.period}）`:''}`;
    if(reqDocs.length)zh+=`；需求版本：${reqDocs.map(d=>`${d.categoryPath?`${d.categoryPath}/`:''}${d.title} v${d.version}`).join('、')}`;
    if(reqSnap.acceptance)zh+=`；验收标准：${reqSnap.acceptance}`;
  }
  let en=`${wfName?`The LOOP “${wfName}”`:'This LOOP'} has a human approval gate at this step`;
  en+=up.length?`: ${up.map(enName).join(', ')} ${up.length>1?'are':'is'} done, and a member with access needs to check the results and approve`:', and a member with access needs to approve';
  en+=down.length?`. Approving continues to ${down.map(enName).join(', ')}`:'. Approving ends the run';
  if(node.rejectTo)en+=`; if it does not pass, send it back to ${enName(node.rejectTo)} to redo`;
  en+='.';
  if(instructions)en+=` Approval requirements: ${instructions}`;
  if(editScope.length)en+=`. Allowed edit scope: ${editScope.join(', ')} (out-of-scope changes are blocked)`;
  if(referencePaths.length)en+=`. Read-only reference code: ${referencePaths.join(', ')} (mounted read-only, never editable)`;
  if(reqSnap.title){
    en+=`. Requirement: ${String(reqSnap.title).trim()}${reqSnap.period?` (${reqSnap.period})`:''}`;
    if(reqDocs.length)en+=`; versions: ${reqDocs.map(d=>`${d.categoryPath?`${d.categoryPath}/`:''}${d.title} v${d.version}`).join(', ')}`;
    if(reqSnap.acceptance)en+=`; acceptance: ${reqSnap.acceptance}`;
  }
  return lfT(zh,en);
}
function approvalArtifactLinksHTML(run,node) {
  if (!node?.id || !run?.artifacts?.length) return '';
  const snapshot = run.workflowSnapshot || {};
  const incoming = new Map();
  for (const edge of snapshot.edges || []) {
    if (!incoming.has(edge.target)) incoming.set(edge.target, []);
    incoming.get(edge.target).push(edge.source);
  }
  const upstream = new Set([node.id]);
  for (const id of upstream) {
    for (const source of incoming.get(id) || []) upstream.add(source);
  }
  // Old linear snapshots may omit edges. The immediately preceding step is
  // also used by the approval explanation for those snapshots.
  if (!incoming.size) {
    const steps = snapshot.nodes || [];
    const index = steps.findIndex(step => step.id === node.id);
    if (index > 0) upstream.add(steps[index-1].id);
  }
  const links = run.artifacts.filter(artifact => {
    if (!upstream.has(artifact.nodeId)||artifact.stale||isRunRetrospectiveArtifact(artifact)) return false;
    const step = run.nodes?.[artifact.nodeId];
    return (artifact.nodeId === node.id || step?.status === 'succeeded') &&
      (!step?.attempt || !artifact.attempt || step.attempt === artifact.attempt);
  });
  if (!links.length) return '';
  const isHtml = artifact => typeof isHTMLArtifact === 'function' && isHTMLArtifact(artifact);
  const htmlLinks = links.filter(isHtml);
  const inlineProtos = htmlLinks.slice(0, 3).map(artifact => {
    const previewUrl = `/api/runs/${encodeURIComponent(run.id)}/artifacts/${encodeURIComponent(artifact.id)}`;
    const frontendPreview = typeof isFrontendPreviewArtifact === 'function' && isFrontendPreviewArtifact(artifact);
    return `<details class="approval-proto-details" data-approval-proto-url="${escapeHTML(previewUrl)}" data-approval-proto-run="${escapeHTML(run.id)}" data-approval-proto-frontend="${frontendPreview?'1':''}" data-approval-proto-title="${escapeHTML(artifactDeliveryName(artifact)||artifact.path||'HTML 原型预览')}">
      <summary>
        <span class="req-asset-kind-pill" data-kind="html">${frontendPreview?'前端预览':'HTML 原型'}</span>
        <span>${escapeHTML(artifactDeliveryName(artifact))}</span>
        <span class="approval-proto-hint">${frontendPreview?'展开前端预览':'展开交互预览'}</span>
      </summary>
      <div class="approval-proto-body"></div>
    </details>`;
  }).join('');
  return `<div class="callout-section"><strong class="callout-label">待审交付物</strong><div class="approval-artifacts">
    ${links.map(artifact => `<button type="button" class="button ghost small" data-review-run="${escapeHTML(run.id)}" data-review-artifact="${escapeHTML(artifact.id)}" title="${escapeHTML(artifact.path||artifact.name)}">${huiIcon(isHtml(artifact)?'globe':'doc')}<span data-i18n-data>${escapeHTML(artifactDeliveryName(artifact))}</span>${isHtml(artifact)?'<span class="req-asset-kind-pill" data-kind="html">HTML 原型</span>':''}</button>`).join('')}
  </div>${inlineProtos}</div>`;
}
function approvalReviewLinksHTML(run,node){
  const artifacts=approvalArtifactLinksHTML(run,node);
  const hasRepositories=(run?.repositories||[]).length||run?.repository?.repositoryId||run?.repository?.name;
  const diff=hasRepositories?`<button type="button" class="button ghost small" data-review-diff="${escapeHTML(run.id)}" data-i18n-data>${huiIcon('doc')}${lfT('查看 AI 修改了哪些代码','Review changed files & code')}</button>`:'';
  const mrBox=run?.id&&node?.id?`<div class="approval-mr-panel" data-run-mrs-run="${escapeHTML(run.id)}" data-run-mrs-node="${escapeHTML(node.id)}" hidden></div>`:'';
  const reviewBox=run?.id&&node?.id?`<div class="approval-review-comments" data-review-comments-run="${escapeHTML(run.id)}" data-review-comments-node="${escapeHTML(node.id)}" hidden></div>`:'';
  if(!artifacts&&!diff&&!mrBox&&!reviewBox)return '';
  return `<div class="approval-review-area">${artifacts||diff?`<div class="approval-review-links">${artifacts}${diff}</div>`:''}${mrBox}${reviewBox}</div>`;
}
function reviewCommentStatusLabel(status){
  return {open:'待处理',reworking:'待确认修复',resolved:'已解决',dismissed:'已忽略'}[status]||status||'待确认修复';
}
function updateApprovalReviewGate(box,runId,nodeId,pending){
  const scope=box.closest('.approval-callout, .human-decision, .ap-card')||document;
  const approve=scope.querySelector('[data-approve]');
  if(!approve)return;
  if(String(approve.dataset.node||nodeId)!==String(nodeId))return;
  if(pending>0){
    approve.dataset.reviewBlocked='1';
    approve.disabled=true;
    approve.title=`还有 ${pending} 条评审项待确认解决`;
    return;
  }
  if(approve.dataset.reviewBlocked==='1'){
    delete approve.dataset.reviewBlocked;
    approve.title='';
    const run=typeof cachedRun==='function'?cachedRun(runId):null;
    const nr=run?.nodes?.[nodeId];
    const browserPending=typeof browserAcceptancePending==='function'&&typeof browserAcceptanceRelevant==='function'&&browserAcceptanceRelevant(run,nodeId,nr)&&browserAcceptancePending(run,nodeId,nr);
    approve.disabled=!!browserPending;
    if(browserPending)approve.title=lfT('请先完成浏览器验收并确认通过','Complete and confirm browser acceptance first');
  }
}
function renderApprovalReviewComments(box,runId,nodeId,comments){
  const relevant=(comments||[]).filter(c=>!c.reviewNodeId||c.reviewNodeId===nodeId);
  if(!relevant.length){
    box.hidden=true;
    box.innerHTML='';
    updateApprovalReviewGate(box,runId,nodeId,0);
    return;
  }
  const pending=relevant.filter(c=>c.status==='reworking').length;
  relevant.sort((a,b)=>(a.status==='reworking'?0:1)-(b.status==='reworking'?0:1)||String(a.createdAt||'').localeCompare(String(b.createdAt||'')));
  box.hidden=false;
  box.innerHTML=`<div class="approval-review-comments-head"><strong>代码评审项</strong><span>${relevant.length} 条 · 待确认 ${pending}</span></div>
    <ul>${relevant.map(c=>{
      const status=String(c.status||'reworking');
      const start=Number(c.startLine||c.line||0),end=Number(c.endLine||c.line||0);
      const range=start&&end&&start!==end?`第 ${Math.min(start,end)}-${Math.max(start,end)} 行`:`第 ${end||start||''} 行`;
      const actions=status==='reworking'
        ?`<button type="button" class="button ghost small" data-review-comment-status="resolved" data-comment-id="${escapeHTML(c.id)}">已解决</button><button type="button" class="button ghost small" data-review-comment-status="dismissed" data-comment-id="${escapeHTML(c.id)}">忽略</button>`
        :`<button type="button" class="button ghost small" data-review-comment-status="reworking" data-comment-id="${escapeHTML(c.id)}">重新打开</button>`;
      const quote=String(c.code||'').trim();
      return `<li class="approval-review-comment is-${escapeHTML(status)}" data-review-comment-id="${escapeHTML(c.id)}">
        <div class="approval-review-comment-head"><span class="approval-review-comment-status is-${escapeHTML(status)}">${escapeHTML(reviewCommentStatusLabel(status))}</span><code title="${escapeHTML(c.file||'')}">${escapeHTML(c.file||'')}</code><small>${escapeHTML(range)}</small><span class="approval-review-comment-actions">${actions}</span></div>
        ${quote?`<pre class="approval-review-comment-quote">${escapeHTML(quote.split('\n').slice(0,3).join('\n'))}${quote.split('\n').length>3?'\n…':''}</pre>`:''}
        <p>${escapeHTML(c.text||'')}</p>
      </li>`;
    }).join('')}</ul>
    ${pending?`<p class="approval-review-comments-hint">先逐条标记已解决或忽略，再确认通过。</p>`:''}`;
  box.querySelectorAll('[data-review-comment-status]').forEach(button=>{
    button.onclick=async()=>{
      const id=button.dataset.commentId,status=button.dataset.reviewCommentStatus;
      if(!id||!status||typeof updateReviewCommentStatus!=='function')return;
      button.disabled=true;
      try{
        await updateReviewCommentStatus(runId,id,status);
        invalidateHydration(runId);
        await hydrateApprovalReviewComments(box.closest('.approval-callout, .human-decision, .ap-card')||box);
      }catch(error){
        button.disabled=false;
        toast(error?.message||String(error||'更新评审项失败'),'err');
      }
    };
  });
  updateApprovalReviewGate(box,runId,nodeId,pending);
}
async function hydrateApprovalReviewComments(root){
  if(!root||typeof root.querySelectorAll!=='function')return;
  const boxes=[...root.querySelectorAll('[data-review-comments-run]')];
  await Promise.all(boxes.map(async box=>{
    const runId=box.dataset.reviewCommentsRun,nodeId=box.dataset.reviewCommentsNode;
    if(!runId||!nodeId||typeof loadReviewComments!=='function')return;
    try{
      const comments=await cachedHydration(`comments:${runId}`,6000,()=>loadReviewComments(runId));
      renderApprovalReviewComments(box,runId,nodeId,comments);
    }catch(_){}
  }));
}
async function refreshReviewCommentPanels(runId){
  if(runId)invalidateHydration(runId);
  const boxes=[...document.querySelectorAll('[data-review-comments-run]')].filter(box=>!runId||box.dataset.reviewCommentsRun===runId);
  await Promise.all(boxes.map(async box=>{
    try{
      const comments=await loadReviewComments(box.dataset.reviewCommentsRun);
      renderApprovalReviewComments(box,box.dataset.reviewCommentsRun,box.dataset.reviewCommentsNode,comments);
    }catch(_){}
  }));
}
function approvalMRStateLabel(state){
  const key=String(state||'').toLowerCase();
  if(key==='merged')return '已合入';
  if(key==='closed')return '已关闭';
  if(key==='opened'||key==='reopened'||key==='unknown'||!key)return '待合入';
  return state;
}
async function loadRunMRs(runId){
  if(!runId)return [];
  const data=await api(`/api/runs/${encodeURIComponent(runId)}/mrs`,{silent:true});
  return Array.isArray(data?.mrs)?data.mrs:[];
}
async function mergeRunMRAndContinue(runId,nodeId,url,target,fromEl){
  if(!runId||!url||queuedRunActionBlocked(runId))return;
  if(!await afConfirm({
    title:'确认合入目标分支',
    message:`将把该 MR 合入 ${target||'目标分支'}，并确认通过当前节点继续下游。`,
    confirmText:'确认合入',
    danger:true,
  }))return;
  if(fromEl)fromEl.disabled=true;
  try{
    await api(`/api/runs/${encodeURIComponent(runId)}/mrs/merge`,{method:'POST',body:JSON.stringify({url})});
    invalidateHydration(runId);
    let approveError='';
    const run=cachedRun(runId),nr=run?.nodes?.[nodeId];
    if(run&&nr?.status==='waiting_approval'&&runAcceptsApproval(run)){
      let blocked=false;
      if(browserAcceptancePending(run,nodeId,nr))blocked=true;
      if(!blocked&&typeof loadReviewComments==='function'){
        try{
          const comments=await loadReviewComments(runId);
          blocked=(comments||[]).some(c=>c.status==='reworking'&&(!c.reviewNodeId||c.reviewNodeId===nodeId));
        }catch(_){}
      }
      if(!blocked){
        try{
          await api(`/api/runs/${encodeURIComponent(runId)}/approve`,{method:'POST',body:JSON.stringify(withHumanContext({nodeId,context:readHumanContext(fromEl)}))});
        }catch(error){approveError=error?.message||String(error||'节点确认失败')}
      }
    }
    if(approveError)toast(`已合入 ${target||'目标分支'}，但节点确认失败：${approveError}`,'err');
    else toast(`已合入 ${target||'目标分支'}，流程继续`,'ok');
    if(typeof refreshRuns==='function')await refreshRuns(true).catch(()=>{});
    if(typeof renderApprovals==='function')await renderApprovals().catch(()=>{});
    if(state.drawerOpen&&state.issueDetailData?.issue&&typeof openIssueDetail==='function')openIssueDetail(state.issueDetailData.issue.id,'sop');
  }catch(error){
    if(fromEl)fromEl.disabled=false;
    toast(error?.message||String(error||'合入目标分支失败'),'err');
  }
}
function renderApprovalMRPanel(box,runId,nodeId,mrs){
  const list=(mrs||[]).filter(mr=>String(mr?.url||'').trim());
  if(!list.length){box.hidden=true;box.innerHTML='';return;}
  box.hidden=false;
  box.innerHTML=`<div class="approval-mr-card">
    <div class="approval-mr-head"><strong>合并请求</strong><span>${list.some(mr=>!['merged','closed'].includes(String(mr.state||'').toLowerCase()))?'说明将合入哪个分支':'已合入目标分支'}</span></div>
    <ul>${list.map(mr=>{
      const url=String(mr.url||'').trim();
      const state=String(mr.state||'opened').toLowerCase();
      const target=String(mr.targetBranch||'').trim();
      const source=String(mr.sourceBranch||'').trim();
      const project=String(mr.project||'');
      const isPR=/\/pull\/\d+/.test(url)||project.startsWith('github:');
      const iid=mr.iid||String(url).match(/(?:merge_requests|pull)\/(\d+)/)?.[1]||'';
      const repo=String(mr.repository||project.split('/').pop()||'仓库');
      const stateLabel=approvalMRStateLabel(state);
      const canMerge=!!target&&!['merged','closed'].includes(state);
      const href=safeURL?safeURL(url):url;
      const flow=target?`<div class="approval-mr-flow">${source?`<code class="approval-mr-branch">${escapeHTML(source)}</code><span class="approval-mr-arrow" aria-hidden="true">→</span>`:''}<code class="approval-mr-branch is-target">${escapeHTML(target)}</code></div>`:'';
      return `<li class="approval-mr-item">
        <div class="approval-mr-row">
          <span class="approval-mr-state is-${escapeHTML(state)}">${escapeHTML(stateLabel)}</span>
          <b class="approval-mr-repo">${escapeHTML(repo)}</b>
          <a class="approval-mr-link" href="${escapeHTML(href)}" target="_blank" rel="noopener noreferrer">${escapeHTML(iid?(isPR?`PR #${iid}`:`MR !${iid}`):'打开 MR')} ↗</a>
          <span class="approval-mr-target">${target?`即将合入 <code>${escapeHTML(target)}</code>`:'尚未识别目标分支'}</span>
          ${canMerge?`<button type="button" class="button primary small" data-merge-run-mr="${escapeHTML(url)}" data-merge-target="${escapeHTML(target)}">合入目标分支并继续</button>`:''}
        </div>${flow}
      </li>`;
    }).join('')}</ul>
  </div>`;
  box.querySelectorAll('[data-merge-run-mr]').forEach(button=>{
    button.onclick=()=>mergeRunMRAndContinue(runId,nodeId,button.dataset.mergeRunMr,button.dataset.mergeTarget||'',button);
  });
}
async function hydrateApprovalMRPanels(root){
  if(!root||typeof root.querySelectorAll!=='function')return;
  const boxes=[...root.querySelectorAll('[data-run-mrs-run]')];
  await Promise.all(boxes.map(async box=>{
    const runId=box.dataset.runMrsRun,nodeId=box.dataset.runMrsNode;
    if(!runId||!nodeId)return;
    try{
      const mrs=await cachedHydration(`mrs:${runId}`,10000,()=>loadRunMRs(runId));
      renderApprovalMRPanel(box,runId,nodeId,mrs);
    }catch(_){}
  }));
}
async function refreshApprovalMRPanels(runId){
  const boxes=[...document.querySelectorAll('[data-run-mrs-run]')].filter(box=>!runId||box.dataset.runMrsRun===runId);
  await Promise.all(boxes.map(async box=>{
    try{
      const mrs=await loadRunMRs(box.dataset.runMrsRun);
      renderApprovalMRPanel(box,box.dataset.runMrsRun,box.dataset.runMrsNode,mrs);
    }catch(_){}
  }));
}
function bindReviewArtifactActions(root,run) {
  hydrateApprovalReviewComments(root);
  hydrateApprovalMRPanels(root);
  hydrateBrowserQAPanels(root);
  root.querySelectorAll('[data-review-diff]').forEach(button=>{
    button.onclick=()=>previewReviewDiff(button.dataset.reviewDiff,button);
  });
  root.querySelectorAll('[data-review-artifact]').forEach(button => {
    button.onclick = async () => {
      const {reviewRun,reviewArtifact} = button.dataset;
      let current = [run,cachedRun(reviewRun),...(state.approvalItems || [])].find(item =>
        item?.id === reviewRun && item.artifacts?.some(artifact => artifact.id === reviewArtifact));
      try {
        if (!current) current = await api(`/api/runs/${encodeURIComponent(reviewRun)}`,{silent:true});
        if (!current?.artifacts?.some(artifact => artifact.id === reviewArtifact)) throw new Error('待审交付物已更新，请刷新后重试');
        await previewArtifact(current,reviewArtifact,button);
      } catch(error) { toast(error.message,'err'); }
    };
  });
  root.querySelectorAll('.approval-proto-details').forEach(details => {
    details.addEventListener('toggle', () => {
      const frontend = details.dataset.approvalProtoFrontend === '1';
      const hint = details.querySelector('.approval-proto-hint');
      if (hint) hint.textContent = details.open ? '收起预览' : (frontend ? '展开前端预览' : '展开交互预览');
      if (!details.open) return;
      const body = details.querySelector('.approval-proto-body');
      if (!body || body.querySelector('iframe') || body.dataset.loading === '1') return;
      const appendFrame = url => {
        body.replaceChildren();
        const frame = document.createElement('iframe');
        frame.title = details.dataset.approvalProtoTitle || 'HTML 原型预览';
        frame.setAttribute('sandbox', frontend ? 'allow-scripts allow-forms allow-modals allow-downloads allow-same-origin' : 'allow-scripts allow-forms');
        frame.setAttribute('referrerpolicy', 'no-referrer');
        frame.src = url || '';
        body.appendChild(frame);
      };
      if (!frontend) {
        appendFrame(details.dataset.approvalProtoUrl || '');
        return;
      }
      body.dataset.loading = '1';
      body.innerHTML = '<div class="req-asset-loading">正在加载完整前端预览…</div>';
      const runId = details.dataset.approvalProtoRun || '';
      const load = forceRetry => {
        body.dataset.loading = '1';
        body.innerHTML = '<div class="req-asset-loading">正在加载完整前端预览…</div>';
        (async () => {
          try {
            const url = await loadRunPreviewSessionURL(runId,undefined,{forceRetry});
            if (!details.open) return;
            appendFrame(url);
          } catch (error) {
            if (!details.open) return;
            body.innerHTML = `<div class="req-asset-loading" role="alert"><span>${escapeHTML(error?.message || '无法加载前端预览')}</span><div class="run-preview-state-actions"><button type="button" class="button ghost small" data-approval-proto-retry>重试</button></div></div>`;
            body.querySelector('[data-approval-proto-retry]')?.addEventListener('click', () => {
              if (body.dataset.loading === '1') return;
              load(true);
            });
          } finally {
            delete body.dataset.loading;
          }
        })();
      };
      load(false);
    });
  });
}
function humanGateSectionsHTML(nr){
  const gate=nr?.gateResult;
  const sections=[];
  const reason=String(gate?.reason||nr?.error||nr?.feedback||'').trim();
  if(reason&&reason!==String(gate?.summary||'').trim()){
    const label=gate?.reason?lfT('Agent 判断依据','Agent assessment'):lfT('执行信息','Execution details');
    sections.push(`<div class="callout-section"><strong class="callout-label" data-i18n-data>${label}</strong><p class="callout-text" data-i18n-data>${escapeHTML(reason)}</p></div>`);
  }
  const findings=(gate?.findings||[]).filter(f=>String(f.evidence||'').trim());
  if(findings.length){
    const items=findings.map(f=>`<li><b>${escapeHTML(f.title||lfT('待确认项','Item to review'))}</b><p>${escapeHTML(f.evidence)}</p></li>`).join('');
    sections.push(`<div class="callout-section"><strong class="callout-label" data-i18n-data>${lfT('逐项证据','Evidence by item')}</strong><ul class="callout-findings" data-i18n-data>${items}</ul></div>`);
  }
  return sections.length?`<details class="approval-evidence"><summary data-i18n-data>${lfT('查看判断依据','Review the evidence')}</summary><div class="approval-evidence-content">${sections.join('')}</div></details>`:'';
}
function clarificationEvidenceHTML(run,kind='approval'){
  const clarification=run?.executionContext?.clarificationInput;
  const label=clarification?.status==='included'&&clarification.source==='conversation'
    ?lfT('本次运行已携带对话中确认的澄清结论与答复','This run included the clarification agreed in the conversation')
    :{
    included:lfT('本次运行已携带澄清结论','This run included the clarification summary'),
    not_ready:lfT('派发时澄清还未完成','Clarification was unfinished when dispatched'),
    missing:lfT('本次运行无可用的澄清结论','No clarification summary was available for this run')
  }[clarification?.status];
  if(!label)return '';
  const cls=kind==='run'?'run-meta-chip run-clarification-evidence':'approval-clarification';
  return `<span class="${cls}" data-i18n-data>${label}${clarification.revision?` · <code>${escapeHTML(clarification.revision)}</code>`:''}</span>`;
}
function approvalQuestionHTML(nr,run,node,nodeId=node?.id){
  const gate=nr?.gateResult;
  const requested=String(gate?.actionRequired||'').trim();
  const exhausted=turnsExhausted(nr);
  const question=exhausted?lfT('是否重试当前节点？','Retry this step?'):requested;
  const summary=String(gate?.summary||'').trim();
  const items=(gate?.findings||[]).map(f=>String(f.title||'').trim()).filter(Boolean);
  const why=!question&&!summary&&!items.length&&node?.type==='approval'?approvalWaitReason(run,node.id):'';
  return `<div class="approval-question">
    ${question?`<b data-i18n-data>${lfT('需要你确认','Your decision is needed')}</b><p data-i18n-data>${escapeHTML(question)}</p>`:''}
    ${summary&&summary!==question?`<div class="approval-summary"><b data-i18n-data>${lfT('结果摘要','Result summary')}</b><p data-i18n-data>${escapeHTML(summary)}</p></div>`:''}
    ${items.length?`<div><b data-i18n-data>${lfT('待答事项','Items to answer')}</b><ul class="callout-findings" data-i18n-data>${items.map(item=>`<li>${escapeHTML(item)}</li>`).join('')}</ul></div>`:''}
    ${why?`<div class="callout-section"><strong class="callout-label" data-i18n-data>${lfT('为什么需要人工确认','Why approval is needed')}</strong><p class="callout-text" data-i18n-data>${escapeHTML(why)}</p></div>`:''}
    ${!question&&!summary&&!items.length&&!why?`<p data-i18n-data>${lfT('请核对交付物和依据，再决定下一步。','Review the deliverables and evidence before deciding how to continue.')}</p>`:''}
    ${nodeApproversHTML(run,nodeId)}
    ${clarificationEvidenceHTML(run)}
  </div>`;
}
function approvalActionScopeHTML(nr,node){
  const note=turnsExhausted(nr)
    ? lfT('重试会重新执行此步骤。选择不重试会将其标记为失败。','Retry runs this step again. Declining marks it as failed.')
    : isScriptWorkflowNode(node)
      ? lfT('通过后继续后续步骤。重试会重新执行当前脚本。','Approving continues the workflow. Retrying runs the current script again.')
      : lfT('通过后继续后续步骤。重试会把答复附到当前步骤并重新执行。','Approving continues the workflow. Retrying includes your answer and runs the current step again.');
  return `<p class="approval-action-scope" data-i18n-data>${note}</p>`;
}
// The server rejects write actions from readers; hide the controls so a
// viewer does not have to click through a 403 to find out. Mirrors
// runWriteGuard/projectMemberWrites: the run's project is its execution
// context project, else its requirement's project; runs without a project,
// projects this client cannot see, and projects with neither an owner nor
// members are writable by any signed-in user.
function runWriteProjectId(run){
  const ctx=run?.executionContext||{};
  const own=String(ctx.projectId||'').trim();
  if(own)return own;
  const issue=ctx.issueId?(state.data?.issues||[]).find(i=>i.id===ctx.issueId):null;
  return String(issue?.projectId||'').trim();
}
function runDecisionBlock(run){
  if(!state.authRequired)return '';
  const user=state.currentUser;
  if(!user)return '';
  if(user.isGuest)return 'guest';
  if(user.isPlatformAdmin)return '';
  const projectId=runWriteProjectId(run);
  if(!projectId)return '';
  const project=(state.data?.projects||[]).find(p=>p.id===projectId);
  if(!project)return '';
  if(!Number(project.ownerId)&&!(project.members||[]).length)return 'unowned';
  const uid=Number(user.id);
  if(uid>0&&Number(project.ownerId)===uid)return '';
  const member=(project.members||[]).find(m=>Number(m.userId)===uid);
  if(!member)return 'outsider';
  return String(member.role||'').trim().toLowerCase()==='viewer'?'viewer':'';
}
function canDecideRun(run){return !runDecisionBlock(run)}
// An approval node may name its approvers, by user or by role (node.approvers
// in a LOOP, nodes[id].approvers in run views); the server
// (requireNodeApprover) then refuses everyone else except platform admins.
function approverRoleOptions(){
  return [
    {id:'owner',label:lfT('项目 Owner','Project owner')},
    {id:'maintainer',label:lfT('项目维护者','Project maintainers')},
    {id:'member',label:lfT('项目成员','Project members')},
    {id:'responsible',label:lfT('运行负责人','Run owner')},
  ];
}
function approverUserIds(approvers){return (approvers?.userIds||[]).map(Number).filter(id=>id>0)}
function approverRoles(approvers){const known=approverRoleOptions().map(r=>r.id);return (approvers?.roles||[]).filter(role=>known.includes(role))}
function approversDesignated(approvers){return approverUserIds(approvers).length>0||approverRoles(approvers).length>0}
// With a run, the run owner role also names who that is for this run.
function approversText(approvers,run){
  const responsible=userDisplay(userById(Number(run?.executionContext?.responsibleUserId)));
  const roles=approverRoles(approvers).map(role=>{
    const label=approverRoleOptions().find(r=>r.id===role).label;
    return role==='responsible'&&responsible?lfT(`${label}（${responsible}）`,`${label} (${responsible})`):label;
  });
  const users=approverUserIds(approvers).map(id=>userDisplay(userById(id))||`用户 ${id}`);
  return [...roles,...users].join(lfT('、',', '));
}
// Mirrors domain.NodeApprovers.Allows: roles resolve against the run's project
// and its responsible user.
function approversAllow(approvers,run,uid){
  if(!(uid>0))return false;
  if(approverUserIds(approvers).includes(uid))return true;
  const project=(state.data?.projects||[]).find(p=>p.id===runWriteProjectId(run));
  const memberRole=(project?.members||[]).filter(m=>Number(m.userId)===uid).map(m=>String(m.role||'').trim().toLowerCase()||'member')[0]||'';
  return approverRoles(approvers).some(role=>role==='owner'?Number(project?.ownerId)===uid
    :role==='responsible'?Number(run?.executionContext?.responsibleUserId)===uid
    :memberRole===role);
}
function nodeApprovers(run,nodeId){
  const node=(run?.workflowSnapshot?.nodes||[]).find(n=>n.id===nodeId);
  return run?.nodes?.[nodeId]?.approvers||(node?.type==='approval'?node.approvers:null)||null;
}
function nodeDecisionBlock(run,nodeId){
  const block=runDecisionBlock(run);
  if(block||!state.authRequired||state.currentUser?.isPlatformAdmin)return block;
  const approvers=nodeApprovers(run,nodeId);
  return approversDesignated(approvers)&&!approversAllow(approvers,run,Number(state.currentUser?.id))?'approver':'';
}
function nodeApproversHTML(run,nodeId){
  const approvers=nodeApprovers(run,nodeId);
  if(!approversDesignated(approvers))return '';
  return `<div class="callout-section approval-assignees"><strong class="callout-label" data-i18n-data>${lfT('指定确认人','Designated approvers')}</strong><p class="callout-text" data-i18n-data>${escapeHTML(approversText(approvers,run))}</p></div>`;
}
function runReadOnlyHTML(run,nodeId){
  const block=nodeId?nodeDecisionBlock(run,nodeId):runDecisionBlock(run);
  const shown=nodeApprovers(run,nodeId);
  const names=block==='approver'&&approversDesignated(shown)?approversText(shown,run):'';
  const text={
    guest:lfT('登录后才能审批或取消这次运行。','Sign in to approve or cancel this run.'),
    outsider:lfT('你不是该项目的成员，不能审批或取消这次运行。','You are not a member of this project, so you cannot approve or cancel this run.'),
    unowned:lfT('该项目尚未设置负责人，只有平台管理员可以审批或取消这次运行。','This project has no owner yet; only a platform administrator can approve or cancel this run.'),
    viewer:lfT('你是该项目的只读成员，不能审批或取消这次运行。','You are a read-only member of this project, so you cannot approve or cancel this run.'),
    approver:lfT(`这一步只能由指定确认人处理：${names}。`,`Only the designated approvers can decide this step: ${names}.`),
  }[block]||'';
  return `<div class="human-decision"><div class="human-gate-brief"><div class="callout-section"><strong class="callout-label">只读</strong><p class="callout-text" data-i18n-data>${text}</p></div></div></div>`;
}
// Waiting starts when the gate asked a human, not when the run started.
function waitingSince(run,nodeId){
  const event=(run?.events||[]).findLast(e=>['gate.waiting','approval.waiting','agent.turns.exhausted','agent.loop.exhausted','node.paused'].includes(e.type)&&(!nodeId||e.nodeId===nodeId)&&Date.parse(e.timestamp)>0);
  if(event)return event.timestamp;
  const node=run?.nodes?.[nodeId];
  return [node?.finishedAt,run?.updatedAt,node?.startedAt,run?.createdAt].find(at=>Date.parse(at)>0)||'';
}
function waitingForText(run,nodeId){
  const since=Date.parse(waitingSince(run,nodeId));
  if(!(since>0))return lfT('未记录等待开始时间','Waiting start time unavailable');
  const seconds=Math.max(0,Math.floor((Date.now()-since)/1000));
  if(seconds<60)return lfT('刚刚进入等待','Just started waiting');
  const plural=(n,one,many)=>`${n} ${n===1?one:many}`;
  if(seconds<3600){const n=Math.floor(seconds/60);return lfT(`已等待 ${n} 分钟`,`Waiting ${n} min`)}
  if(seconds<86400){const n=Math.floor(seconds/3600);return lfT(`已等待 ${n} 小时`,`Waiting ${plural(n,'hour','hours')}`)}
  const n=Math.floor(seconds/86400);
  return lfT(`已等待 ${n} 天`,`Waiting ${plural(n,'day','days')}`);
}
// 卡在 / 暂停于 后面是 LOOP 里用户起的步骤名：整句按语言生成，标 data-i18n-data 防止步骤名被片段翻译。
function approvalStepMetaHTML(paused,stepName){
  const name=escapeHTML(stepName||lfT('确认','Approval'));
  return `<span data-i18n-data>${paused?lfT(`暂停于「${name}」`,`Paused at “${name}”`):lfT(`卡在「${name}」`,`Stuck at “${name}”`)}</span>`;
}
const APPROVAL_REMINDER_DELAY_MS=60*60*1000;
function approvalOverdue(run,nodeId=waitingNodeId(run)){
  const start=Date.parse(waitingSince(run,nodeId));
  return Boolean(nodeId)&&!run.pauseRequested&&start>0&&Date.now()-start>=APPROVAL_REMINDER_DELAY_MS;
}

function approvalReminderPreferenceKey(){
  const user=state.currentUser;
  return user?.id&&!user.isGuest?`agentflow.approvalReminders.v1.${user.id}`:'';
}
function approvalRemindersEnabled(key=approvalReminderPreferenceKey()){
  try{return Boolean(key&&localStorage.getItem(key)==='on'&&window.Notification?.permission==='granted')}
  catch{return false}
}
let approvalReminderInFlight=false;
async function checkApprovalReminders(){
  const key=approvalReminderPreferenceKey();
  if(!approvalRemindersEnabled(key)||approvalReminderInFlight)return;
  approvalReminderInFlight=true;
  try{
    const runs=await api('/api/runs?responsible=me',{silent:true});
    if(key!==approvalReminderPreferenceKey()||!approvalRemindersEnabled(key))return;
    const seen=new Map(JSON.parse(localStorage.getItem(key+'.seen')||'[]'));
    const waiting=new Map();
    let newlyPending=0,overdue=0;
    for(const run of runs||[]){
      const nodeId=waitingNodeId(run);
      if(run.status!=='waiting'||run.kind==='workspace'||run.workflowSnapshot?.collaborationMode==='group'||
        run.workflowId==='scheduled-baseline-align'||Number(run.executionContext?.responsibleUserId)!==Number(state.currentUser.id)||
        !nodeId||run.pauseRequested||nodeDecisionBlock(run,nodeId))continue;
      const node=run.nodes[nodeId];
      const marker=JSON.stringify([run.id,nodeId,node.attempt,node.reworkCount]);
      const late=approvalOverdue(run,nodeId);
      if(late&&seen.get(marker)!=='overdue')overdue++;
      if(!late&&!seen.has(marker))newlyPending++;
      waiting.set(marker,late||seen.get(marker)==='overdue'?'overdue':'pending');
    }
    if(newlyPending||overdue){
      const lines=[
        newlyPending?lfT(`${newlyPending} 条运行需要你确认。`,`${newlyPending} runs need your decision.`):'',
        overdue?lfT(`${overdue} 条运行已等待至少 1 小时。`,`${overdue} runs have been waiting for at least an hour.`):'',
      ];
      const notification=new window.Notification(lfT('LOOP 等待确认','LOOP awaiting approval'),{body:lines.filter(Boolean).join(' '),tag:key});
      notification.onclick=()=>{
        window.focus();
        switchView('approvals');
        notification.close();
      };
    }
    localStorage.setItem(key+'.seen',JSON.stringify([...waiting]));
  }catch{}finally{approvalReminderInFlight=false}
}
function paintApprovalReminderButton(){
  const button=$('#approvalReminderToggle');
  if(!button)return;
  let channel=$('#approvalChannelSetup');
  if(!channel){
    channel=document.createElement('button');
    channel.id='approvalChannelSetup';
    channel.type='button';
    channel.className='button ghost';
    channel.setAttribute('data-i18n-data','');
    channel.setAttribute('data-i18n-data-attrs','title');
    channel.onclick=()=>switchView('bots');
    button.after(channel);
  }
  channel.hidden=!approvalReminderPreferenceKey();
  channel.textContent=lfT('配置通道提醒','Set up channel reminders');
  channel.title=lfT('为 LOOP 选择已绑定会话的 Bot。节点待确认满 1 小时，关闭页面也会收到再次提醒。','Select a Bot with a linked chat for the LOOP. If the step is still waiting after one hour, the chat gets another reminder even with this page closed.');
  button.hidden=typeof window.Notification?.requestPermission!=='function'||!approvalReminderPreferenceKey();
  if(button.hidden)return;
  const enabled=approvalRemindersEnabled();
  button.textContent=enabled?lfT('关闭浏览器提醒','Turn off browser reminders'):lfT('开启浏览器提醒','Enable browser reminders');
  button.title=lfT('页面开启时，提醒分派给我的待确认运行，并在等待 1 小时后再次提醒。','While this page is open, get notified of assigned approvals and reminded after one hour.');
  button.setAttribute('aria-pressed',String(enabled));
}
function bindApprovalReminders(){
  const button=$('#approvalReminderToggle');
  if(!button||typeof window.Notification?.requestPermission!=='function'||button.dataset.bound)return;
  button.dataset.bound='true';
  button.onclick=async()=>{
    const key=approvalReminderPreferenceKey();
    if(!key)return;
    try{
      if(approvalRemindersEnabled(key)){
        localStorage.removeItem(key);
        paintApprovalReminderButton();
        return;
      }
      if(await window.Notification.requestPermission()!=='granted'){
        toast(lfT('请在浏览器的网站权限中允许通知。','Allow notifications in your browser’s site permissions.'));
        return;
      }
      if(key!==approvalReminderPreferenceKey())return;
      localStorage.setItem(key,'on');
      paintApprovalReminderButton();
      void checkApprovalReminders();
    }catch{
      toast(lfT('浏览器无法保存提醒设置。','Could not save the browser reminder preference.'),'err');
    }
  };
  window.addEventListener('focus',()=>void checkApprovalReminders());
  setInterval(()=>void checkApprovalReminders(),60000);
}
function decisionBuildJobsOf(run){
  if(Array.isArray(run?.buildJobs))return run.buildJobs;
  if(Array.isArray(run?.jobs))return run.jobs;
  return run?.buildJob?[run.buildJob]:[];
}
function decisionBuildFailureLabel(kind){
  return {dependency:lfT('构建失败：依赖问题','Build failed: dependency'),environment:lfT('构建失败：环境问题','Build failed: environment'),code:lfT('构建失败：代码问题','Build failed: code'),unknown:lfT('构建失败：待查明','Build failed: unknown')}[kind]||lfT('构建失败','Build failed');
}
function decisionRiskListHTML(items){
  if(!items.length)return `<p class="decision-empty" data-i18n-data>${lfT('暂未发现明确风险点','No obvious risk found')}</p>`;
  return `<ul class="decision-risk-list">${items.map(item=>`<li class="decision-risk-item is-${escapeHTML(item.tone||'warn')}"><span class="decision-risk-dot" aria-hidden="true"></span><div><b data-i18n-data>${escapeHTML(item.text)}</b>${item.detail?`<small data-i18n-data>${escapeHTML(item.detail)}</small>`:''}</div></li>`).join('')}</ul>`;
}
function decisionRiskItems(run,nr){
  const items=[];
  const bv=nr?.browserVerification;
  if(bv){
    const qa=String(bv.qaStatus||'').toLowerCase();
    const report=bv.qaReport||{};
    const fails=(report.checks||[]).filter(c=>String(c.status||'').toLowerCase()==='failed');
    if(qa==='failed'||qa==='unavailable'){
      if(fails.length)fails.slice(0,3).forEach(c=>items.push({tone:'danger',text:c.name||c.id||lfT('自动验收未通过','Automatic check failed'),detail:String(c.detail||'').slice(0,140)}));
      else items.push({tone:'danger',text:qa==='unavailable'?lfT('未检测到可用的自动验收浏览器','No browser available for automatic acceptance'):lfT('自动验收未通过','Automatic acceptance failed')});
    }else if(qa==='pending'||qa==='running'||!qa){
      items.push({tone:'warn',text:lfT('自动验收尚未完成','Automatic acceptance is still running')});
    }
    const shots=report.screenshots||[];
    const drift=shots.filter(s=>String(s.visual||'')==='changed');
    if(drift.length)items.push({tone:'warn',text:lfT(`${drift.length} 张截图与基线有差异`,`${drift.length} screenshots differ from baseline`),detail:drift.slice(0,2).map(s=>`${s.label||s.name||''} ${Number(s.diffPercent||0).toFixed(2)}%`).join(' · ')});
  }
  const gate=nr?.gateResult;
  (gate?.findings||[]).forEach(f=>{const t=String(f.title||'').trim();if(t)items.push({tone:'warn',text:t,detail:String(f.evidence||'').trim().slice(0,160)})});
  if(nr?.error)items.push({tone:'danger',text:lfT('节点执行错误','Execution error'),detail:String(nr.error).slice(0,160)});
  for(const job of decisionBuildJobsOf(run)){
    if(job?.failureKind)items.push({tone:'danger',text:decisionBuildFailureLabel(job.failureKind),detail:String(job.error||'').slice(0,160)});
  }
  return items;
}
function decisionDiffPlaceholderHTML(run){
  const hasRepositories=(run?.repositories||[]).length||run?.repository?.repositoryId||run?.repository?.name;
  if(!hasRepositories)return `<p class="decision-empty" data-i18n-data>${lfT('本次运行没有关联代码仓库，无需审查代码改动。','This run has no linked repository, so there is no code change to review.')}</p>`;
  return `<div class="decision-diff-loading" data-decision-diff-body><p class="decision-empty" data-i18n-data>${lfT('正在整理改动重点…','Summarizing the diff focus…')}</p></div>`;
}
function decisionFocusSectionHTML(runId,nodeId,nr,node,run,{browserPanel='',requirementDocs='',reviewLinks='',actions='',title='',question=''}={}){
  const riskItems=decisionRiskItems(run,nr);
  return `<section class="decision-focus" data-decision-focus data-run="${escapeHTML(runId||'')}" data-node="${escapeHTML(nodeId||'')}">
    <div class="decision-focus-head"><span class="decision-kicker" data-i18n-data>${lfT('当前决策','Current decision')}</span><b data-i18n-data>${escapeHTML(title||lfT('需要你确认','Your decision is needed'))}</b></div>
    ${question?`<div class="decision-focus-question">${question}</div>`:''}
    <div class="decision-focus-grid">
      <div class="decision-block decision-block-risk"><span class="decision-block-label" data-i18n-data>${lfT('风险点','Risks')}</span><div data-decision-risks>${decisionRiskListHTML(riskItems)}</div></div>
      <div class="decision-block decision-block-diff"><span class="decision-block-label" data-i18n-data>${lfT('Diff 重点','Diff focus')}</span><div data-decision-diff>${decisionDiffPlaceholderHTML(run)}</div></div>
      <div class="decision-block decision-block-preview"><span class="decision-block-label" data-i18n-data>${lfT('预览效果','Preview')}</span><div data-decision-preview>${browserPanel||`<p class="decision-empty" data-i18n-data>${lfT('本步骤没有前端预览。','This step has no frontend preview.')}</p>`}</div></div>
    </div>
    ${requirementDocs}${reviewLinks}${actions}
  </section>`;
}
function humanDecisionPanelHTML(runId,nodeId,nr,node,nodes,run=cachedRun(runId)){
  if(run?.status==='queued')return '';
  if(run&&!run.pauseRequested&&runRecoveryKind(nr))return failedNodeRecoveryCalloutHTML(runId,node||{id:nodeId},nr,{run});
  const field=isScriptWorkflowNode(node)?'':humanContextFieldHTML(nr?.gateResult?.actionRequired||nr?.gateResult?.findings?.length||node?.taskPrompt);
  const buttons=waitingActionButtons(runId,nodeId,nr,node,nodes,run);
  const browserPanel=browserAcceptancePanelHTML(runId,nodeId,nr,run);
  const requirementDocs=requirementDocsSnapshotHTML(run);
  const actions=!nodeDecisionBlock(run,nodeId)?(buttons?`${field}<div class="ap-buttons">${buttons}</div>${approvalActionScopeHTML(nr,node)}`:''):runReadOnlyHTML(run,nodeId);
  const title=turnsExhausted(nr)?lfT('是否重试当前节点','Retry this step?'):(nr?.gateResult?.decision==='human'?lfT('等待人工确认','Waiting for human confirmation'):lfT('需要人工判断','Review needed'));
  const focus=decisionFocusSectionHTML(runId,nodeId,nr,node,run,{
    browserPanel,requirementDocs,reviewLinks:approvalReviewLinksHTML(run,node),actions,title,
    question:approvalQuestionHTML(nr,run,node,nodeId),
  });
  return `<div class="human-decision decision-surface" data-human-context-root>${focus}${humanGateSectionsHTML(nr)}</div>`;
}
function failedNodeId(run){
  const nodes=run?.workflowSnapshot?.nodes||[];
  for(const n of nodes){if(run?.nodes?.[n.id]?.status==='failed')return n.id}
  for(const [id,nr] of Object.entries(run?.nodes||{})){if(nr?.status==='failed')return id}
  return '';
}
function isScriptWorkflowNode(node){return node?.type==='script'||node?.type==='command'}
function cachedRun(runId){
  const id=String(runId||'');
  const candidates=[state.activeRun,state.issueDetailData?.run,(state.data.runs||[]).find(r=>r.id===id)].filter(r=>r?.id===id);
  return candidates.find(r=>r?.workflowSnapshot?.nodes?.length)||candidates[0]||null;
}
function failedNodeDef(run){
  const id=failedNodeId(run);
  if(!id)return null;
  return (run?.workflowSnapshot?.nodes||[]).find(n=>n.id===id)||(state.data.workflows||[]).find(w=>w.id===run?.workflowId)?.nodes?.find(n=>n.id===id)||null;
}
function runRetryNeedsContext(run){
  if(!run||run.status==='cancelled')return false;
  const node=failedNodeDef(run);
  if(node)return !isScriptWorkflowNode(node);
  const nodes=(run?.workflowSnapshot?.nodes||[]).length?(run.workflowSnapshot.nodes):((state.data.workflows||[]).find(w=>w.id===run?.workflowId)?.nodes||[]);
  if(nodes.length&&nodes.every(isScriptWorkflowNode))return false;
  return true;
}
function nodeHasRoutingEdges(run,node){
  const edges=run?.workflowSnapshot?.edges||[];
  return edges.some(edge=>edge.source===node?.id&&edge.condition);
}
function nodeNeedsRoutingDecision(run,node){
  return nodeHasRoutingEdges(run,node)&&!run?.nodes?.[node?.id]?.routeDecision;
}
function canRecoverScript(run,node){
  const result=run?.nodes?.[node?.id];
  const failed=run?.status==='failed'&&result?.status==='failed';
  const paused=run?.status==='waiting'&&run.pauseRequested&&result?.status==='waiting_approval';
  return (failed||paused)&&!run.cancelRequested&&isScriptWorkflowNode(node)&&!nodeNeedsRoutingDecision(run,node)&&canDecideRun(run);
}
function advancedScriptRecoveryHTML(run,node){
  if(!canRecoverScript(run,node))return '';
  const label=run.pauseRequested?lfT('跳过已暂停的脚本','Skip paused script'):lfT('跳过失败脚本','Skip failed script');
  return `<details class="run-advanced-recovery"><summary data-i18n-data>${lfT('高级恢复','Advanced recovery')}</summary><p data-i18n-data>${lfT('仅在你已独立核对脚本要求的结果时使用。此操作会记录一次人工跳过，并立即继续下游步骤。','Use this only after independently verifying the script’s required results. The override is recorded and downstream steps continue immediately.')}</p><button type="button" class="button danger-outline small" data-pass-node="${escapeHTML(run.id)}" data-node="${escapeHTML(node.id)}" data-i18n-data>${label}</button></details>`;
}
function runAcceptsApproval(run){
  return !run||(['running','waiting'].includes(run.status)&&!run.pauseRequested&&!run.cancelRequested);
}
function runRecoveryKind(result){
  if(!['waiting_approval','failed'].includes(result?.status))return '';
  if(result.recoveryState)return ['missing_node_result','repository_snapshot_mismatch'].includes(result.recoveryState)?result.recoveryState:'';
  if(result.failureKind)return result.failureKind;
  const detail=String(result.error||'');
  if(/origin differs from the frozen clone url/i.test(detail))return 'repository_snapshot_mismatch';
  if(!result.gateResult&&/(未收到 |未调用 |clear |^)submit_gate_result|without a terminal result/i.test(detail))return 'missing_node_result';
  return '';
}
function runRecoveryGuidance(result){
  switch(runRecoveryKind(result)){
    case 'missing_node_result':
      return {
        reason:lfT('执行器退出前没有提交可验证的节点结果，流程停在这里。','The executor exited before submitting a result that this step could verify.'),
        next:lfT('先核对本次产物和 Worker 日志，再重试当前节点。反复发生时请检查角色与门禁配置。','Check this attempt’s deliverables and Worker logs, then retry the step. If it happens again, check the role and gate configuration.')
      };
    case 'repository_snapshot_mismatch':
      return {
        reason:lfT('工作区连接的仓库地址与本次运行发起时保存的地址不同。','The repository in the workspace points to a different remote than the address saved when this run started.'),
        next:lfT('如果项目已更换仓库或地址，请按当前绑定新发起一次运行。原运行重试或更新 LOOP 定义仍沿用发起时保存的仓库。若绑定没变，请修复工作区后再重试原运行。','If the project changed repositories or remotes, start a new run with the current binding. Retrying or updating the LOOP definition keeps the repository saved with this run. If the binding is still correct, repair the workspace before retrying this run.'),
        newRun:true
      };
    default:
      return null;
  }
}
function failureDiagnosticsHTML(reason){
  return reason?`<details class="run-failure-diagnostics"><summary data-i18n-data>${lfT('技术诊断','Technical diagnostics')}</summary><pre class="callout-error-pre" data-i18n-data>${escapeHTML(reason)}</pre></details>`:'';
}
function restartWithCurrentConfigButtonHTML(run){
  const issueId=run.executionContext?.issueId||issueIdForRun(run.id);
  const inIssue=issueId&&state.drawerOpen&&state.issueDetailData?.issue?.id===issueId;
  const text=issueId?(inIssue?lfT('按当前配置重新派发','Dispatch again with current settings'):lfT('打开需求并重新派发','Open requirement and dispatch again')):lfT('按当前配置发起新运行','Start a new run with current settings');
  return `<button type="button" class="button primary small" data-run-recovery-new="${escapeHTML(run.id)}" data-i18n-data>${text}</button>`;
}
function restartWithCurrentConfig(runId){
  const run=cachedRun(runId);
  if(!run)return toast(lfT('请刷新运行详情后重试','Refresh the run details and try again'),'err');
  const issueId=run.executionContext?.issueId||issueIdForRun(run.id);
  if(issueId){
    if(state.drawerOpen&&state.issueDetailData?.issue?.id===issueId)return triggerIssue(issueId);
    return openIssueDetail(issueId,'sop');
  }
  const projectId=run.executionContext?.projectId||state.projectFilter||'';
  if(!runnableWorkflowOptions().some(workflow=>workflow.id===run.workflowId))return toast(lfT('当前项目无法运行原 LOOP。请先在流程列表选择可用流程。','The original LOOP is unavailable in this project. Choose an available workflow first.'),'err');
  return openRunModal(run.workflowId,{projectId});
}
function failedResumePanelHTML(run){
  const runId=run?.id||run;
  const node=run&&typeof run==='object'?failedNodeDef(run):null;
  const result=run?.nodes?.[node?.id];
  if(runRecoveryKind(result))return failedNodeRecoveryCalloutHTML(runId,node,result,{run});
  // Keep the label one whole string: English mode translates whole text nodes,
  // and concatenating 补充信息并重试 + 失败节点 leaves "retryFailed step".
  const retry=isScriptWorkflowNode(node)?'重试失败节点':'补充信息并重试失败节点';
  const field=isScriptWorkflowNode(node)?'':humanContextFieldHTML();
  return `<div class="human-decision" data-human-context-root>${field}<div class="ap-buttons"><button type="button" class="button primary small" data-resume-run="${escapeHTML(runId)}">${retry}</button></div></div>`;
}
function failedNodeRecoveryCalloutHTML(runId,node,nr,{run=cachedRun(runId),advanced=false}={}){
  const nodeTitle=escapeHTML(workflowStepDisplayName(run?.workflowSnapshot,node)||lfT('当前节点','Current step'));
  const gate=nr?.gateResult;
  const recovery=runRecoveryGuidance(nr);
  const sections=[];
  if(recovery){
    sections.push(`<div class="callout-section"><strong class="callout-label" data-i18n-data>${lfT('失败原因','Failure cause')}</strong><p class="callout-text" data-i18n-data>${recovery.reason}</p></div><p class="callout-hint" data-i18n-data>${recovery.next}</p>`);
  }else if(gate){
    const agentOwnsFailure=gate.decision==='fail'||gate.decision==='rework';
    const reason=agentOwnsFailure?(gate.reason||nr?.error||'未提供'):(nr?.error||'未提供');
    sections.push(`<div class="callout-section"><strong class="callout-label">失败原因</strong><p class="callout-text">${escapeHTML(reason)}</p>${credentialActionHTML(reason)}</div>`);
    if(!agentOwnsFailure){
      const terminalNote=gate.decision==='pass'?'pass：Agent 认为任务已完成，但节点客观校验未通过':('Agent 提交了 '+escapeHTML(gate.decision||'未知终态')+'，节点随后失败');
      sections.push(`<div class="callout-section"><strong class="callout-label">Agent 终态</strong><p class="callout-text">${terminalNote}</p></div>`);
    }
    if(gate.summary){
      sections.push(`<div class="callout-section"><strong class="callout-label">摘要</strong><p class="callout-text">${escapeHTML(gate.summary)}</p></div>`);
    }
    if(gate.findings&&gate.findings.length){
      const items=gate.findings.map(f=>`<li><b>${escapeHTML(f.title||'失败项')}</b>${f.evidence?`<p>${escapeHTML(f.evidence)}</p>`:''}</li>`).join('');
      sections.push(`<div class="callout-section"><strong class="callout-label">失败证据</strong><ul class="callout-findings">${items}</ul></div>`);
    }
  }else if(nr?.error){
    sections.push(`<div class="callout-section"><strong class="callout-label">失败原因</strong><p class="callout-text" data-i18n-data>${escapeHTML(String(nr.error).split(/\r?\n/)[0])}</p>${credentialActionHTML(nr.error)}</div>`);
  }
  const isScript=isScriptWorkflowNode(node),waiting=nr?.status==='waiting_approval';
  if(!recovery){
    const hint=nodeNeedsRoutingDecision(run,node)?lfT('该步骤负责选择下游分支，重试后才能生成有效路由。','This step selects a downstream branch. Retry it to generate a valid route.')
      :lfT('重试从当前节点开始，已完成的上游步骤会保留。','Retry starts with this step and keeps completed upstream steps.');
    sections.push(`<p class="callout-hint" data-i18n-data>${hint}</p>`);
  }
  const field=isScript?'':humanContextFieldHTML();
  const retryAction=`data-retry-node="${escapeHTML(runId)}" data-node="${escapeHTML(node?.id||'')}"`;
  const retryLabel=recovery?.newRun?lfT('修复后重试原运行','Retry this run after repair'):lfT('重试当前节点','Retry this step');
  const retry=`<button type="button" class="button ${recovery?.newRun?'ghost':'primary'} small" ${retryAction} data-i18n-data>${retryLabel}</button>`;
  const issue=(state.data.issues||[]).find(item=>item.id===(run?.executionContext?.issueId||issueIdForRun(runId)));
  const allowed=canDecideRun(run)&&!run?.cancelRequested&&!issueExecutionBlocked(issue);
  const actions=allowed?`${field}<div class="ap-buttons">${recovery?.newRun&&run?restartWithCurrentConfigButtonHTML(run):''}${retry}</div>${advanced?advancedScriptRecoveryHTML(run,node):''}`:'';
  return `<div class="approval-callout failed" data-human-context-root><div class="callout-head"><div class="callout-title-row"><span class="callout-badge failed">${lfT('执行异常','Execution problem')}</span><b class="callout-title" data-i18n-data>${waiting?lfT('需要恢复执行','Execution recovery needed'):lfT('节点已失败','Step failed')}</b><span class="callout-node-name">${lfT('步骤：','Step: ')}<b data-i18n-data>${nodeTitle}</b></span></div></div><div class="callout-content">${sections.join('')}</div>${actions}${failureDiagnosticsHTML(nr?.error)}</div>`;
}
async function passFailedNode(runId,nodeId,fromEl){
  if(!runId||!nodeId||fromEl?.disabled)return;
  if(queuedRunActionBlocked(runId))return;
  const issue=(state.data.issues||[]).find(i=>i.id===issueIdForRun(runId))||state.issueDetailData?.issue;
  const blocked=issueExecutionBlocked(issue);if(blocked)return toast(blocked,'err');
  // /api/runs (list) responses are summaries with an empty workflowSnapshot
  // (see publicRun(run, summary=true) server-side), and failed runs never
  // start the live SSE stream that would otherwise backfill state.data.runs
  // with the full snapshot. So prefer whichever cached copy of this run
  // actually carries workflowSnapshot.nodes instead of trusting list order.
  const run=cachedRun(runId);
  const node=run?.workflowSnapshot?.nodes?.find(n=>n.id===nodeId);
  if(!canRecoverScript(run,node))return toast(lfT('此节点当前无法跳过，请刷新后检查恢复选项。','This step cannot be skipped in its current state. Refresh to check recovery options.'),'err');
  const result=run.nodes[nodeId];
  const expected={status:result.status,attempt:result.attempt||0,reworkCount:result.reworkCount||0};
  const name=node.name||nodeId;
  if(fromEl)fromEl.disabled=true;
  try{
    if(!await afConfirm({title:lfT('确认跳过脚本','Confirm script override'),
      message:lfT(`请先确认「${name}」要求的结果已独立核对。继续会把脚本记为人工跳过，并立即执行下游步骤。`,`Verify the required results for “${name}” before proceeding. This records an override and immediately continues downstream.`),
      messageData:true,confirmText:lfT('跳过脚本并继续','Skip script and continue'),danger: true}))return;
    await api(`/api/runs/${encodeURIComponent(runId)}/pass`,{method:'POST',body:JSON.stringify(withHumanContext({nodeId,expected,context:readHumanContext(fromEl)}))});
    toast(lfT('已记录人工跳过，流程继续','Override recorded. The run continues.'),'ok');
    startLiveRun(runId);
    Promise.all([refreshIssues(),refreshRuns(true)]).catch(()=>{});
    renderApprovals(true);
    if(state.drawerOpen&&state.issueDetailData?.issue)openIssueDetail(state.issueDetailData.issue.id,'sop');
  }catch(e){toast(e.message,'err')}
  finally{if(fromEl)fromEl.disabled=false}
}
function restoredSOPResumeNode(run){
  if(!run?.pauseRequested||run.workflowSnapshot?.collaborationMode==='group')return null;
  const event=[...(run.events||[])].reverse().find(e=>e.type==='group.sop_restored');
  const nr=run.nodes?.[event?.nodeId];
  if(nr?.status!=='pending'||nr.activity!=='切回 SOP，等待继续')return null;
  return run.workflowSnapshot?.nodes?.find(n=>n.id===event.nodeId)||null;
}
function pausedWorkflowNodes(run){
  const current=run?.workflowSnapshot?.nodes?.length?run.workflowSnapshot:((state.data.workflows||[]).find(w=>w.id===run?.workflowId)||state.workflow||run?.workflowSnapshot||{});
  const nodes=current.nodes||[];
  let paused=nodes.filter(node=>{const nr=run?.nodes?.[node.id];return nr?.status==='waiting_approval'&&String(nr.activity||'').includes('用户暂停')});
  const restored=restoredSOPResumeNode(run);
  if(!paused.length&&restored)paused=[restored];
  if(!paused.length&&run?.pauseRequested){
    paused=nodes.filter(node=>run?.nodes?.[node.id]?.status==='waiting_approval');
  }
  return paused;
}
function isRunPausedForAgent(run){
  return pausedWorkflowNodes(run).some(node=>!isScriptWorkflowNode(node));
}
function refreshRunSOPButtonHTML(run){
  if(!run||!['waiting','failed','cancelled','succeeded'].includes(run.status)||
    Object.values(run.nodes||{}).some(n=>['running','pending_input'].includes(n?.status)))return '';
  const latest=(state.data.workflows||[]).find(w=>w.id===run.workflowId);
  if(!latest)return '';
  const snapshot=run.workflowSnapshot?.id?run.workflowSnapshot:cachedRun(run.id)?.workflowSnapshot;
  const current=snapshot?.id?snapshot:null;
  if(!current)return '';
  const same=
    (Number(latest.version||0)===Number(current.version||0)&&Number(latest.revision||0)===Number(current.revision||0));
  if(same)return '';
  const version=`v${latest.version||1} #${latest.revision||0}`;
  return `<button class="button ghost small" data-refresh-run-sop="${escapeHTML(run.id)}">更新为最新 LOOP（${escapeHTML(version)}）</button>`;
}
function pausedRunPanelHTML(run,{advanced=false}={}){
  const paused=pausedWorkflowNodes(run);
  const agentPaused=paused.some(node=>!isScriptWorkflowNode(node));
  const scriptPaused=paused.some(node=>isScriptWorkflowNode(node));
  const pausedScriptNode=paused.find(node=>isScriptWorkflowNode(node));
  const restored=restoredSOPResumeNode(run);
  const idlePause=!paused.length&&!restored;
  const detail=restored
    ? lfT(`将从「${escapeHTML(restored.name||restored.id)}」重新启动 LOOP，保留已完成的上游结果。已有文件和平台变更不会回退，后续节点将重新检查当前工作区。`,
        `The LOOP restarts from “${escapeHTML(restored.name||restored.id)}” and keeps the finished upstream results. Existing files and platform changes are not rolled back; later steps re-check the current workspace.`)
    : idlePause
    ? lfT('当前没有被打断的步骤。继续后会接着执行尚未完成的节点；如果流程已经走完，运行会正常结束。',
        'No step was interrupted. Resuming continues with the steps that have not finished; if the LOOP already ran to the end, the run just completes.')
    : agentPaused
    ? lfT(`Agent 将优先接续原有 CLI 对话；若暂停前尚未建立会话，则在原工作区重新启动${scriptPaused?'；脚本会保留工作区并从头重新执行':''}。补充信息只会提供给 Agent。`,
        `The agent resumes its existing CLI conversation when possible; if there was none before the pause, it starts again in the same workspace${scriptPaused?', while scripts keep the workspace and rerun from the start':''}. Extra context is only given to the agent.`)
    : lfT('继续时会在当前工作区从头执行已暂停的脚本。','Resuming runs the paused script from the beginning in the current workspace.');
  const recovery=advanced&&pausedScriptNode&&!restored?advancedScriptRecoveryHTML(run,pausedScriptNode):'';
  const resumeLabel='直接继续';
  return `<div class="approval-callout paused-run-callout" data-human-context-root><div class="callout-head"><div class="callout-title-row"><span class="callout-badge human">运行已暂停</span><b class="callout-title">流程已暂停执行</b></div></div><div class="callout-content"><p class="callout-text" data-i18n-data>${detail}</p></div>${agentPaused?humanContextFieldHTML():''}<div class="ap-buttons"><button class="button primary" data-resume-paused="${escapeHTML(run.id)}">${resumeLabel}</button>${refreshRunSOPButtonHTML(run)}</div>${recovery}</div>`;
}
function approvalCalloutHTML(node,nr,nodes,run=state.activeRun){
  nodes=nodes||state.activeRun?.workflowSnapshot?.nodes||[];
  if(run&&!run.pauseRequested&&runRecoveryKind(nr))return failedNodeRecoveryCalloutHTML(run.id,node,nr,{run});
  const field=isScriptWorkflowNode(node)?'':humanContextFieldHTML(nr?.gateResult?.actionRequired||nr?.gateResult?.findings?.length||node?.taskPrompt);
  const nodeTitle=escapeHTML(node?.name||node?.id||'当前节点');
  const gate=nr?.gateResult;
  const buttons=waitingActionButtons(run?.id||'',node?.id||'',nr,node,nodes,run,false);
  const title=turnsExhausted(nr)?'对话轮次已用尽':(gate?.decision==='human'?'等待人工确认':'需要人工判断');
  const actions=!nodeDecisionBlock(run,node?.id)?(buttons?`${field}<div class="ap-buttons">${buttons}</div>${approvalActionScopeHTML(nr,node)}`:''):runReadOnlyHTML(run,node?.id);
  const approvalKey=JSON.stringify([node?.id,nr?.attempt||0,nr?.reworkCount||0,gate?.decision||'']);
  const browserPanel=browserAcceptancePanelHTML(run?.id||'',node?.id||'',nr,run);
  const focus=decisionFocusSectionHTML(run?.id||'',node?.id||'',nr,node,run,{
    browserPanel,requirementDocs:requirementDocsSnapshotHTML(run),reviewLinks:approvalReviewLinksHTML(run,node),actions,title,
    question:approvalQuestionHTML(nr,run,node,node?.id),
  });
  return `<div class="approval-callout human decision-callout" data-human-context-root data-run-approval="${escapeHTML(approvalKey)}"><div class="callout-head"><div class="callout-title-row"><span class="callout-badge human">待确认</span><b class="callout-title">${title}</b><span class="callout-node-name">${lfT('步骤：','Step: ')}<b data-i18n-data>${nodeTitle}</b></span></div></div>${focus}${humanGateSectionsHTML(nr)}</div>`;
}
function actionBusyStart(button){
  if(!button)return false;
  if(button.disabled)return false;
  button.disabled=true;
  button.classList.add('is-loading');
  button.setAttribute('aria-busy','true');
  return true;
}
function actionBusyEnd(button){
  if(!button)return;
  delete button.dataset.loadingBusy;
  button.classList.remove('is-loading');
  button.disabled=false;
  button.removeAttribute('aria-busy');
}
async function retryWaitingNode(runId,nodeId,fromEl){
  if(queuedRunActionBlocked(runId))return;
  if(fromEl?.disabled)return;
  const issue=(state.data.issues||[]).find(i=>i.id===issueIdForRun(runId))||state.issueDetailData?.issue;
  const blocked=issueExecutionBlocked(issue);if(blocked)return toast(blocked,'err');
  const nr=cachedRun(runId)?.nodes?.[nodeId];
  const reason=turnsExhausted(nr)?'对话轮次用尽后人工确认重试':(nr?.status==='failed'||runRecoveryKind(nr)?'恢复执行，重试当前节点':'人工确认重试本节点');
  const context=readHumanContext(fromEl);
  if(fromEl)fromEl.disabled=true;
  try{await requestRunActivation(runId,'retry',withHumanContext({nodeId,reason,context}));const run=await syncRunControlState(runId);toast(runControlToast(run,'已确认重试本节点'),'ok');renderApprovals(true);if(state.drawerOpen&&state.issueDetailData?.issue)openIssueDetail(state.issueDetailData.issue.id,'sop')}catch(e){toast(e.message,'err')}finally{actionBusyEnd(fromEl)}
}
async function declineRetry(runId,nodeId,fromEl){if(queuedRunActionBlocked(runId))return;if(fromEl?.disabled)return;if(fromEl)fromEl.disabled=true;try{if(!await afConfirm({title:'放弃重试确认',message:'确定不重试？本节点将失败，整条 LOOP 停止。',confirmText:'确认不重试',danger: true}))return;await api(`/api/runs/${runId}/decline-retry`,{method:'POST',body:JSON.stringify({nodeId})});toast('已选择不重试，节点失败','ok');renderApprovals(true);if(state.drawerOpen&&state.issueDetailData?.issue)openIssueDetail(state.issueDetailData.issue.id,'sop')}catch(e){toast(e.message,'err')}finally{actionBusyEnd(fromEl)}}
async function pauseRun(runId){
  if(queuedRunActionBlocked(runId))return;
  if(!await afConfirm({title:lfT('暂停运行确认','Pause run'),message:lfT('确定暂停当前运行？正在执行的节点会安全中断，工作区会保留，稍后可补充信息后继续。','Pause this run? Running steps will be safely interrupted and the workspace will be preserved so you can add context and resume later.'),confirmText:lfT('确认暂停','Pause')}))return;
  try{
    await api(`/api/runs/${encodeURIComponent(runId)}/pause`,{method:'POST'});
    patchCachedRun(runId,{pauseRequested:true});
    toast('已暂停','ok');
    startLiveRun(runId);
    paintRunControl(runId);
    Promise.all([refreshIssues(),refreshRuns(true)]).catch(()=>{});
  }catch(e){toast(e.message,'err')}
}
async function resumePausedRun(runId,fromEl){
  if(queuedRunActionBlocked(runId))return;
  const context=readHumanContext(fromEl);
  try{
    await requestRunActivation(runId,'resume',{context});
    const run=await syncRunControlState(runId);
    toast(runControlToast(run,'已继续运行'),'ok');
    Promise.all([refreshIssues(),refreshRuns(true)]).catch(()=>{});
    if(state.drawerOpen&&state.issueDetailData?.issue)openIssueDetail(state.issueDetailData.issue.id,'sop');
  }catch(e){toast(e.message,'err')}
}
function patchCachedRun(runId,patch){
  if(!runId||!patch)return;
  if(state.activeRun?.id===runId)state.activeRun={...state.activeRun,...patch};
  if(state.issueDetailData?.run?.id===runId)state.issueDetailData.run={...state.issueDetailData.run,...patch};
  const i=(state.data.runs||[]).findIndex(r=>r.id===runId);
  if(i>=0)state.data.runs[i]={...state.data.runs[i],...patch};
}
function paintRunControl(runId){
  const run=state.activeRun?.id===runId?state.activeRun:(state.data.runs||[]).find(r=>r.id===runId);
  if(run&&state.selectedRun===runId)renderRunDetail(run);
  renderRuns();
  if(state.drawerOpen&&state.issueDetailData?.run?.id===runId)renderIssueDetailTab();
}
function bindPausedResumeActions(root){
  root.querySelectorAll('[data-resume-paused]').forEach(button=>{
    const field=button.closest('[data-human-context-root]')?.querySelector('[data-human-context]');
    const update=()=>{button.textContent=String(field?.value||'').trim()?'补充信息并继续':'直接继续'};
    field?.addEventListener('input',update);update();
    button.onclick=()=>resumePausedRun(button.dataset.resumePaused,button);
  });
}
async function refreshRunSOP(runId){
  let current;
  try{current=await api(`/api/runs/${encodeURIComponent(runId)}`,{silent:true})}catch(e){return toast(e.message,'err')}
  const latest=(state.data.workflows||[]).find(w=>w.id===current?.workflowId);
  if(!latest)return toast('未找到最新 LOOP','err');
  if(Number(latest.version||0)===Number(current.workflowSnapshot?.version||0)&&Number(latest.revision||0)===Number(current.workflowSnapshot?.revision||0))return toast('当前运行已使用最新 LOOP');
  if(!await afConfirm({title:'更新 LOOP 确认',message:'确定把当前运行更新为最新 LOOP？已完成的同名节点和产物会保留，新节点会加入待执行；当前运行环境保持不变。',confirmText:'确认更新'}))return;
  try{
    await api(`/api/runs/${encodeURIComponent(runId)}/refresh-sop`,{method:'POST'});
    const [run]=await Promise.all([api(`/api/runs/${encodeURIComponent(runId)}`),refreshIssues(),refreshRuns(true)]);
    if(run?.id){
      const index=(state.data.runs||[]).findIndex(r=>r.id===run.id);
      if(index>=0)state.data.runs[index]=run;
      if(state.selectedRun===runId){state.activeRun=run;renderRunDetail(run)}
    }
    if($('#approvalsView')?.classList.contains('active'))await renderApprovals(true);
    if(state.drawerOpen&&state.issueDetailData?.issue)openIssueDetail(state.issueDetailData.issue.id,'sop');
    toast('已更新为最新 LOOP','ok');
  }catch(e){toast(e.message,'err')}
}
async function refreshRunAfterBrowserAcceptance(runId){
  invalidateHydration(runId);
  try{
    const full=await api(`/api/runs/${encodeURIComponent(runId)}`,{silent:true});
    if(full?.id){
      if(state.activeRun?.id===runId)state.activeRun=full;
      if(state.issueDetailData?.run?.id===runId)state.issueDetailData.run=full;
      const i=(state.data.runs||[]).findIndex(r=>r.id===runId);
      if(i>=0)state.data.runs[i]={...state.data.runs[i],...full};
    }
  }catch(e){}
  if($('#approvalsView')?.classList.contains('active'))await renderApprovals(true);
  if(state.drawerOpen&&state.issueDetailData?.issue)openIssueDetail(state.issueDetailData.issue.id,'sop');
  if(state.activeRun?.id===runId&&state.selectedRun===runId)renderRunDetail(state.activeRun);
}
async function openBrowserAcceptance(runId,nodeId,fromEl){
  if(!runId||!nodeId||fromEl?.disabled)return;
  if(queuedRunActionBlocked(runId))return;
  const run=cachedRun(runId),nr=run?.nodes?.[nodeId];
  if(!runAcceptsApproval(run)||(nr&&nr.status!=='waiting_approval'))return toast(lfT('当前节点已不在等待验收状态，请刷新运行。','This step is no longer waiting for acceptance. Refresh the run.'),'err');
  if(fromEl)fromEl.disabled=true;
  let win=null;
  try{win=window.open('about:blank','_blank')}catch{}
  try{
    const payload={nodeId};
    const backendUrl=typeof readPreviewBackend==='function'?readPreviewBackend(runId):'';
    if(backendUrl)payload.backendUrl=backendUrl;
    const res=await api(`/api/runs/${encodeURIComponent(runId)}/browser-acceptance/open`,{method:'POST',body:JSON.stringify(payload)});
    if(!res?.url){
      if(win){try{win.close()}catch{}}
      toast(lfT('非前端项目无需浏览器验收','This non-frontend project does not need browser acceptance.'),'ok');
      await refreshRunAfterBrowserAcceptance(runId);
      return;
    }
    if(win)win.location.href=res.url;else window.open(res.url,'_blank','noopener');
    const qa=String(res?.browserVerification?.qaStatus||'').toLowerCase();
    toast(qa==='passed'?lfT('已打开前端预览，自动验收已通过，请人工确认','Frontend preview opened; automatic acceptance already passed. Confirm manually.'):lfT('已打开前端预览，正在自动验收，通过后再人工确认','Frontend preview opened. Automatic acceptance is running; confirm manually after it passes.'),'ok');
    await refreshRunAfterBrowserAcceptance(runId);
    if(qa!=='passed')ensureBrowserQAPoll(runId,nodeId);
  }catch(e){
    if(win){try{win.close()}catch{}}
    toast(e.message,'err');
  }finally{if(fromEl)fromEl.disabled=false}
}
async function confirmBrowserAcceptance(runId,nodeId,fromEl){
  if(!runId||!nodeId||fromEl?.disabled)return;
  if(queuedRunActionBlocked(runId))return;
  const run=cachedRun(runId),nr=run?.nodes?.[nodeId];
  if(!browserAcceptanceOpened(nr?.browserVerification,nr))return toast(lfT('请先打开前端预览完成浏览器验收','Open the frontend preview before confirming browser acceptance.'),'err');
  if(!browserAcceptanceQAReady(nr?.browserVerification))return toast(lfT('请等待自动验收通过后再人工确认','Wait for the automatic acceptance checks to pass before confirming.'),'err');
  if(fromEl)fromEl.disabled=true;
  try{
    if(!await afConfirm({title:lfT('确认浏览器验收并继续','Confirm browser acceptance and continue'),message:lfT('自动验收已通过。请确认你已在浏览器中检查过前端预览，页面与交互符合预期。确认后将直接继续下游，不需要再点一次“确认通过”。','Automatic checks passed. Confirm you checked the preview in the browser and the pages and interactions are acceptable. Confirming now also continues downstream so you do not need to approve twice.'),confirmText:lfT('确认并继续','Confirm and continue')}))return;
    await api(`/api/runs/${encodeURIComponent(runId)}/browser-acceptance/confirm`,{method:'POST',body:JSON.stringify({nodeId})});
    let approved=false,approveError='';
    try{
      let reviewBlocked=false;
      if(typeof loadReviewComments==='function'){
        const comments=await loadReviewComments(runId).catch(()=>[]);
        reviewBlocked=(comments||[]).some(c=>c.status==='reworking'&&(!c.reviewNodeId||c.reviewNodeId===nodeId));
      }
      if(!reviewBlocked){
        await api(`/api/runs/${encodeURIComponent(runId)}/approve`,{method:'POST',body:JSON.stringify(withHumanContext({nodeId,context:readHumanContext(fromEl)}))});
        approved=true;
      }
    }catch(error){approveError=error?.message||String(error||'节点继续失败')}
    if(approveError)toast(`已确认浏览器验收，但节点继续失败：${approveError}`,'err');
    else if(approved)toast(lfT('已确认浏览器验收，流程继续下游','Browser acceptance confirmed; workflow continues'),'ok');
    else toast(lfT('已确认浏览器验收，请先处理待解决评审项再确认通过','Browser acceptance confirmed. Resolve the pending review items before approving.'),'ok');
    await refreshRunAfterBrowserAcceptance(runId);
  }catch(e){toast(e.message,'err')}
  finally{if(fromEl)fromEl.disabled=false}
}
function decisionRunForFocus(runId){
  const id=String(runId||'');
  if(typeof cachedRun==='function'){const cached=cachedRun(id);if(cached)return cached}
  const candidates=[state.activeRun,state.issueDetailData?.run,(state.data?.runs||[]).find(r=>r.id===id),...(state.approvalItems||[])].filter(r=>r?.id===id);
  return candidates[0]||null;
}
function decisionDiffSummaryHTML(files,runId,run){
  const list=Array.isArray(files)?files:[];
  if(!list.length)return `<p class="decision-empty" data-i18n-data>${lfT('没有检测到代码改动。','No code changes detected.')}</p><button type="button" class="button ghost small" data-decision-open-diff="${escapeHTML(runId)}">${escapeHTML(lfT('查看 Diff','Open diff'))}</button>`;
  const ordered=['risk','config','code','test','docs','other'];
  const labels={risk:'高风险',config:'配置与依赖',code:'业务代码',test:'测试',docs:'文档',other:'其他'};
  const groups={};
  for(const file of list){const meta=diffFocusMeta(file.path||file.oldPath||'');(groups[meta.id]=groups[meta.id]||[]).push(file)}
  const focusFiles=list.slice().sort((a,b)=>{
    const ma=diffFocusMeta(a.path||a.oldPath||''),mb=diffFocusMeta(b.path||b.oldPath||'');
    return (mb.risk-ma.risk)||((Number(b.added||0)+Number(b.deleted||0))-(Number(a.added||0)+Number(a.deleted||0)));
  }).slice(0,3);
  const chips=ordered.filter(id=>groups[id]).map(id=>`<span class="decision-diff-chip${id==='risk'?' is-risk':''}">${labels[id]} ${groups[id].length}</span>`).join('');
  const top=focusFiles.map(file=>{
    const meta=diffFocusMeta(file.path||file.oldPath||'');
    return `<li><span class="decision-file-cat is-${escapeHTML(meta.id)}">${escapeHTML(meta.label)}</span><code title="${escapeHTML(file.path||file.oldPath||'')}">${escapeHTML(file.path||file.oldPath||'')}</code><small>+${Number(file.added||0)} -${Number(file.deleted||0)}</small></li>`;
  }).join('');
  return `<div class="decision-diff-summary"><div class="decision-diff-chips">${chips}</div><ul class="decision-diff-files">${top}</ul><button type="button" class="button ghost small" data-decision-open-diff="${escapeHTML(runId)}">${escapeHTML(lfT('查看完整 Diff 并按风险筛选','Open full diff with risk filters'))}</button></div>`;
}
async function hydrateDecisionFocus(root){
  if(!root||typeof root.querySelectorAll!=='function')return;
  const panels=[...root.querySelectorAll('[data-decision-focus]')];
  await Promise.all(panels.map(async panel=>{
    const runId=panel.dataset.run,nodeId=panel.dataset.node;
    if(!runId)return;
    const run=decisionRunForFocus(runId)||{};
    let nr=run?.nodes?.[nodeId]||{};
    const tasks=[];
    let comments=null,jobs=null,sections=null,diffError=false,qaData=null;
    if(typeof loadReviewComments==='function')tasks.push(cachedHydration(`comments:${runId}`,6000,()=>loadReviewComments(runId)).then(c=>{comments=Array.isArray(c)?c:[]}).catch(()=>{}));
    if((nr?.browserVerification)||run?.workflowSnapshot?.preview?.enabled)tasks.push(cachedHydration(`qa:${runId}:${nodeId}`,4000,()=>loadBrowserQA(runId,nodeId)).then(d=>{qaData=d}).catch(()=>{}));
    tasks.push(cachedHydration(`buildjobs:${runId}`,3000,()=>api(`/api/runs/${encodeURIComponent(runId)}/build-jobs`,{silent:true})).then(d=>{jobs=Array.isArray(d?.jobs)?d.jobs:[]}).catch(()=>{}));
    const hasRepositories=(run?.repositories||[]).length||run?.repository?.repositoryId||run?.repository?.name;
    if(hasRepositories)tasks.push(cachedHydration(`diff:${runId}`,15000,()=>api(`/api/runs/${encodeURIComponent(runId)}/workspace/diff?base=recorded`,{silent:true})).then(s=>{if(Array.isArray(s))sections=s}).catch(()=>{diffError=true}));
    await Promise.all(tasks);
    if(!panel.isConnected)return;
    if(qaData){
      const baseBV=nr?.browserVerification||{};
      const report=qaData.report||baseBV.qaReport;
      nr={...nr,browserVerification:{...baseBV,...(qaData.browserVerification||{}),qaStatus:report?.status||qaData.browserVerification?.qaStatus||baseBV.qaStatus,qaReport:report||baseBV.qaReport}};
    }
    const items=decisionRiskItems({...run,buildJobs:jobs||[]},nr);
    if(Array.isArray(comments)){
      const pending=comments.filter(c=>c.status==='reworking'&&(!c.reviewNodeId||c.reviewNodeId===nodeId));
      if(pending.length)items.unshift({tone:'danger',text:lfT(`${pending.length} 条代码评审项待逐条确认解决`,`${pending.length} review comments to resolve one by one`),detail:pending.slice(0,2).map(c=>`${c.file||''} ${String(c.text||'').slice(0,40)}`).join(' · ')});
      const drafts=comments.filter(c=>c.draft).length;
      if(drafts)items.unshift({tone:'warn',text:lfT(`${drafts} 条新评论尚未提交打回`,`${drafts} new comments not yet submitted`)});
    }
    const riskBox=panel.querySelector('[data-decision-risks]');
    if(riskBox)riskBox.innerHTML=decisionRiskListHTML(items);
    if(Array.isArray(sections)){
      const files=[];
      if(typeof parseUnifiedDiffFiles==='function')for(const section of sections)files.push(...(parseUnifiedDiffFiles(section.diff||'')||[]));
      const diffBox=panel.querySelector('[data-decision-diff]');
      if(diffBox){
        diffBox.innerHTML=decisionDiffSummaryHTML(files,runId,run);
        diffBox.querySelectorAll('[data-decision-open-diff]').forEach(btn=>{btn.onclick=()=>{if(typeof previewReviewDiff==='function')previewReviewDiff(btn.dataset.decisionOpenDiff,btn)};wrapButtonLoading(btn)});
      }
    }else if(diffError||hasRepositories){
      const diffBox=panel.querySelector('[data-decision-diff]');
      if(diffBox){
        diffBox.innerHTML=`<p class="decision-empty" data-i18n-data>${lfT('当前工作区改动暂不可读取（可能已回收），仍可打开 Diff 查看已记录内容。','The workspace diff is unavailable right now (the workspace may be recycled). Open the diff to review recorded changes.')}</p><button type="button" class="button ghost small" data-decision-open-diff="${escapeHTML(runId)}">${escapeHTML(lfT('查看完整 Diff','Open full diff'))}</button>`;
        diffBox.querySelectorAll('[data-decision-open-diff]').forEach(btn=>{btn.onclick=()=>{if(typeof previewReviewDiff==='function')previewReviewDiff(btn.dataset.decisionOpenDiff,btn)};wrapButtonLoading(btn)});
      }
    }
    const previewBox=panel.querySelector('[data-decision-preview]');
    if(previewBox&&Array.isArray(jobs)&&jobs.length){
      previewBox.querySelectorAll('[data-decision-build-state]').forEach(el=>el.remove());
      const job=jobs.find(j=>String(j?.status||'')==='running')||jobs[0];
      const buildRow=document.createElement('div');
      buildRow.className='decision-build-state is-'+String(job.status||'').toLowerCase();
      buildRow.dataset.decisionBuildState='1';
      const label=job.status==='running'?(job.activity||job.stage||lfT('构建中','Building')):job.status==='succeeded'?lfT('构建完成','Build finished'):job.status==='lost'?lfT('构建进程丢失，等待重跑','Build process lost; waiting for restart'):lfT('构建失败','Build failed');
      const kind=job.failureKind?decisionBuildFailureLabel(job.failureKind):'';
      buildRow.innerHTML=`<div class="decision-build-head"><span data-i18n-data>${escapeHTML(lfT('自动构建','Automatic build'))}</span><b data-i18n-data>${escapeHTML(label)}</b>${kind?`<em data-i18n-data>${escapeHTML(kind)}</em>`:''}</div>${job.error?`<small data-i18n-data>${escapeHTML(String(job.error).slice(0,220))}</small>`:''}${job.outputTail?`<details><summary data-i18n-data>${escapeHTML(lfT('查看构建日志尾部','Show build log tail'))}</summary><pre>${escapeHTML(job.outputTail)}</pre></details>`:''}`;
      previewBox.insertBefore(buildRow,previewBox.firstChild);
    }
  }));
}
function bindWaitingActions(root){
  if(!root)return;
  bindReviewArtifactActions(root);
  hydrateDecisionFocus(root);
  root.querySelectorAll('[data-browser-open]').forEach(b=>b.onclick=()=>openBrowserAcceptance(b.dataset.browserOpen,b.dataset.node,b));
  root.querySelectorAll('[data-browser-confirm]').forEach(b=>b.onclick=()=>confirmBrowserAcceptance(b.dataset.browserConfirm,b.dataset.node,b));
  root.querySelectorAll('[data-browser-qa-replay]').forEach(b=>b.onclick=()=>openBrowserQAReplay(b.dataset.browserQaReplay,b.dataset.node));
  root.querySelectorAll('[data-browser-qa-retry]').forEach(b=>b.onclick=()=>retryBrowserAcceptanceQA(b.dataset.browserQaRetry,b.dataset.node,b));
  root.querySelectorAll('[data-approve]').forEach(b=>b.onclick=()=>approveRun(b.dataset.approve,b.dataset.node,b));
  root.querySelectorAll('[data-issue-merge-mr]').forEach(b=>b.onclick=()=>mergeRunMRAndContinue(b.dataset.mergeRun,'',b.dataset.issueMergeMr,b.dataset.mergeTarget||'',b));
  root.querySelectorAll('[data-reject]').forEach(b=>b.onclick=()=>rejectRun(b.dataset.reject,b.dataset.node,b));
  root.querySelectorAll('[data-retry-node]').forEach(b=>b.onclick=()=>retryWaitingNode(b.dataset.retryNode,b.dataset.node,b));
  root.querySelectorAll('[data-pass-node]').forEach(b=>b.onclick=()=>passFailedNode(b.dataset.passNode,b.dataset.node,b));
  root.querySelectorAll('[data-run-recovery-new]').forEach(b=>b.onclick=()=>restartWithCurrentConfig(b.dataset.runRecoveryNew));
  root.querySelectorAll('[data-decline-retry]').forEach(b=>b.onclick=()=>declineRetry(b.dataset.declineRetry,b.dataset.node,b));
  bindPausedResumeActions(root);
  root.querySelectorAll('[data-refresh-run-sop]').forEach(b=>b.onclick=()=>refreshRunSOP(b.dataset.refreshRunSop));
  guardButtonLoading(root,'button');
}
function approvalItems(){
  const waiting=scopedRuns((state.data.runs||[]).filter(r=>{
    if(r.status!=='waiting')return false;
    // Workspaces and retired groups never request LOOP approval.
    if(r.kind==='workspace'||r.workflowSnapshot?.collaborationMode==='group')return false;
    // 基线对齐不再等人确认：不进「待我确认」，由引擎自动合入。
    return r.workflowId!=='scheduled-baseline-align'&&r.workflowSnapshot?.id!=='scheduled-baseline-align';
  }));
  const uid=state.currentUser&&!state.currentUser.isGuest?Number(state.currentUser.id):0;
  // 登录用户只看分派给自己的流程；responsibleUserId 为 0 的历史/无主流程对所有人可见，
  // 避免升级后旧数据被藏没（可用新增的「取消流程」清理）。
  if(!uid)return waiting;
  // 指定了确认人的人工门禁只进被指定人的「待我确认」，不再按运行责任人分派。
  return waiting.filter(r=>{
    const approvers=Object.values(r.nodes||{}).find(n=>n?.status==='waiting_approval')?.approvers;
    if(approvers?.userIds?.length||approvers?.roles?.length)return approversAllow(approvers,r,uid);
    const rid=Number(r.executionContext?.responsibleUserId||0);return rid===0||rid===uid;
  });
}
// /api/bootstrap 不带 runs，首屏单独拉一次，否则徽标要等进了「待我确认」才出现。
async function preloadApprovalBadge(){try{const runs=await api('/api/runs',{silent:true});if(Array.isArray(runs)){state.data.runs=runs;updateApprovalBadge()}}catch{}}
async function cancelRunFlow(runId){
  if(!await afConfirm({title:'取消流程确认',message:'确定取消该流程？取消后将不再出现在待我确认列表，对应需求可重新派发。',confirmText:'确认取消',danger: true}))return;
  try{await api(`/api/runs/${encodeURIComponent(runId)}/cancel`,{method:'POST'});toast('流程已取消','ok');await renderApprovals()}catch(e){toast(e.message,'err')}
}
async function approveRun(runId,nodeId,fromEl){
  if(queuedRunActionBlocked(runId))return;
  if(fromEl?.disabled)return;
  const run=cachedRun(runId),node=run?.nodes?.[nodeId];
  if(!runAcceptsApproval(run)||(node&&(node.status!=='waiting_approval'||runRecoveryKind(node)||turnsExhausted(node))))return toast(lfT('当前节点需要恢复或已经处理。请刷新运行。','This step needs recovery or has already been handled. Refresh the run.'),'err');
  if(browserAcceptancePending(run,nodeId,node))return toast(lfT('当前是前端项目，请先打开浏览器预览并确认浏览器验收通过','This is a frontend project. Open the browser preview and confirm browser acceptance first.'),'err');
  if(fromEl)fromEl.disabled=true;
  try{
    await api(`/api/runs/${encodeURIComponent(runId)}/approve`,{method:'POST',body:JSON.stringify(withHumanContext({nodeId,context:readHumanContext(fromEl)}))});
    invalidateHydration(runId);
    toast('已批准，流程继续','ok');
    await renderApprovals();
    if(state.drawerOpen&&state.issueDetailData?.issue)openIssueDetail(state.issueDetailData.issue.id,'sop');
  }catch(e){toast(e.message,'err')}finally{actionBusyEnd(fromEl)}
}
async function rejectRun(runId,nodeId,fromEl){
  if(queuedRunActionBlocked(runId))return;
  if(fromEl?.disabled)return;
  const target=String(fromEl?.dataset?.target||'').trim(),targetName=String(fromEl?.dataset?.targetName||target).trim();
  if(!target)return toast(lfT('当前节点没有配置上游返工目标','This step has no upstream step to send work back to'),'err');
  if(fromEl)fromEl.disabled=true;
  const reason=await afPrompt({title:lfT(`退回上游「${targetName}」重做`,`Send work back to “${targetName}”`),titleData:true,message:lfT(`将重置「${targetName}」及其全部下游节点。请输入返工原因：`,`This resets “${targetName}” and everything after it. Enter the reason:`),messageData:true,defaultValue:lfT('验证未通过，请上游修复后重新提交','Verification failed — fix it upstream and resubmit')});
  if(reason===null||reason===undefined){actionBusyEnd(fromEl);return}
  try{
    await api(`/api/runs/${runId}/reject`,{method:'POST',body:JSON.stringify(withHumanContext({nodeId,targetId:target,reason,context:readHumanContext(fromEl)}))});
    invalidateHydration(runId);
    toast(lfT(`已退回「${targetName}」，开始重跑后续流程`,`Sent back to “${targetName}”. Rerunning downstream`),'ok',undefined,{data:true});
    await renderApprovals();
    if(state.drawerOpen&&state.issueDetailData?.issue)openIssueDetail(state.issueDetailData.issue.id,'sop');
  }catch(e){toast(e.message,'err')}finally{actionBusyEnd(fromEl)}
}
function approvalStatusBadgeHTML(paused){
  const [tone,icon,label]=paused?['neutral','pause','已暂停']:['warn','pending-review','待确认'];
  return `<span class="hui-badge" data-tone="${tone}" data-stage-icon="${icon}">${huiIcon(icon)}<span class="hui-badge-label">${label}</span></span>`;
}
// ---------- 批量处理 ----------
// 审批动作仍然是「每次运行 × 节点」一次判定；批量只是在页面上把同一组
// /approve、/reject 接口串行调用一遍，逐条收集结果，不合并、不跳过校验。
function approvalKey(runId,nodeId){return `${runId}::${nodeId||''}`}
function approvalSelection(){
  if(!(state.approvalSelection instanceof Set))state.approvalSelection=new Set();
  return state.approvalSelection;
}
function approvalNodeDef(r){
  const nodeId=waitingNodeId(r);
  if(!nodeId)return null;
  return (r?.workflowSnapshot?.nodes||[]).find(n=>n.id===nodeId)||null;
}
function approvalSelectable(r){
  if(!r||r.status!=='waiting'||!runAcceptsApproval(r))return false;
  const nodeId=waitingNodeId(r),nr=r.nodes?.[nodeId];
  if(nodeDecisionBlock(r,nodeId))return false;
  return !!nodeId&&nr?.status==='waiting_approval'&&!turnsExhausted(nr)&&!runRecoveryKind(nr)&&!browserAcceptancePending(r,nodeId,nr);
}
function approvalSelectedRuns(items){
  const selection=approvalSelection();
  return (items||[]).filter(r=>approvalSelectable(r)&&selection.has(approvalKey(r.id,waitingNodeId(r))));
}
function pruneApprovalSelection(items){
  const selection=approvalSelection(),valid=new Set((items||[]).filter(approvalSelectable).map(r=>approvalKey(r.id,waitingNodeId(r))));
  for(const key of [...selection])if(!valid.has(key))selection.delete(key);
  if(valid.size<2)selection.clear();
  return selection;
}
function approvalBatchEnabled(){return (state.approvalItems||[]).filter(approvalSelectable).length>=2}
function approvalSelectBoxHTML(r){
  if(!approvalSelectable(r)||!approvalBatchEnabled())return '';
  const key=approvalKey(r.id,waitingNodeId(r)),checked=approvalSelection().has(key)?' checked':'';
  return `<label class="ap-batch-check" title="选中后可批量处理"><input type="checkbox" data-ap-select="${escapeHTML(r.id)}" data-ap-node="${escapeHTML(waitingNodeId(r))}"${checked} aria-label="选中这条待确认"></label>`;
}
function approvalBatchBarHTML(items){
  const selectable=(items||[]).filter(approvalSelectable);
  if(selectable.length<2)return '';
  const chosen=approvalSelectedRuns(items),all=chosen.length===selectable.length,disabled=chosen.length?'':' disabled';
  return `<label class="ap-batch-check ap-batch-all"><input type="checkbox" data-ap-select-all${all?' checked':''}>${lfT(`全选可审批的 ${selectable.length} 条`,`Select all ${selectable.length} approvable`)}</label><span class="ap-batch-count" data-ap-batch-count>${approvalBatchCountText(chosen.length)}</span><span class="ap-batch-tip">${lfT('逐条执行原有审批，结果会汇总','Each run is approved in turn; results are summed up')}</span><span class="ap-batch-actions"><button type="button" class="button ghost small" data-ap-batch-reject${disabled}>${lfT('批量退回上游','Send back upstream')}</button><button type="button" class="button primary small" data-ap-batch-approve${disabled}>${lfT('批量通过','Approve selected')}</button></span>`;
}
function approvalBatchCountText(n){return lfT(`已选 ${n} 条`,`${n} selected`)}
// A bulk failure line pairs the LOOP name (user data, kept as typed) with the server error. The
// summary toast is marked as user data, so in English the error is translated here on its own.
function approvalFailureLine(run,err){
  const name=run?.workflowSnapshot?.name||run?.id||'',msg=String(err?.message||err||'');
  return lfT(`${name}：${msg}`,`${name}: ${typeof window.lfTranslate==='function'?window.lfTranslate(msg):msg}`);
}
function refreshApprovalBatchUI(){
  const items=state.approvalItems||[],chosen=approvalSelectedRuns(items),selectable=items.filter(approvalSelectable);
  document.querySelectorAll('#approvalList [data-ap-select]').forEach(box=>{
    const on=approvalSelection().has(approvalKey(box.dataset.apSelect,box.dataset.apNode));
    box.checked=on;box.closest('.ap-card')?.classList.toggle('is-selected',on);
  });
  const all=document.querySelector('#approvalBatch [data-ap-select-all]');
  if(all)all.checked=selectable.length>0&&chosen.length===selectable.length;
  const count=document.querySelector('#approvalBatch [data-ap-batch-count]');
  if(count)count.textContent=approvalBatchCountText(chosen.length);
  document.querySelectorAll('#approvalBatch [data-ap-batch-approve],#approvalBatch [data-ap-batch-reject]').forEach(b=>{b.disabled=!chosen.length});
}
async function batchApproveApprovals(){
  const items=approvalSelectedRuns(state.approvalItems||[]);
  if(!items.length)return toast(lfT('请先勾选要批量通过的条目','Select the runs to approve first'),'err');
  if(!await afConfirm({title:lfT(`批量通过 ${items.length} 条`,`Approve ${items.length} ${items.length===1?'run':'runs'}`),message:lfT(`将逐条批准这 ${items.length} 条运行当前的人工确认节点，批准后各自继续下游。批量通过不会携带卡片里填写的补充上下文。`,`This approves the current human gate of ${items.length} ${items.length===1?'run':'runs'} one by one, and each continues downstream. Bulk approve does not carry any extra context typed on the cards.`),messageData:true,confirmText:lfT(`确认通过 ${items.length} 条`,`Approve ${items.length}`)}))return;
  const passed=[],failed=[];
  for(const r of items){
    const nodeId=waitingNodeId(r);
    try{await api(`/api/runs/${encodeURIComponent(r.id)}/approve`,{method:'POST',body:JSON.stringify({nodeId})});passed.push(approvalKey(r.id,nodeId))}
    catch(e){failed.push(approvalFailureLine(r,e))}
  }
  passed.forEach(key=>approvalSelection().delete(key));
  await renderApprovals(false);
  if(state.drawerOpen&&state.issueDetailData?.issue)openIssueDetail(state.issueDetailData.issue.id,'sop');
  if(!failed.length)return toast(lfT(`已批量通过 ${passed.length} 条`,`Approved ${passed.length} ${passed.length===1?'run':'runs'}`),'ok',undefined,{data:true});
  toast(lfT(`已通过 ${passed.length} 条，${failed.length} 条失败：${failed.slice(0,3).join('；')}${failed.length>3?'…':''}`,
    `Approved ${passed.length}, ${failed.length} failed: ${failed.slice(0,3).join('; ')}${failed.length>3?'…':''}`),'err',undefined,{data:true});
}
async function batchRejectApprovals(){
  const items=approvalSelectedRuns(state.approvalItems||[]);
  if(!items.length)return toast(lfT('请先勾选要批量退回的条目','Select the runs to send back first'),'err');
  const nodesOf=r=>r.workflowSnapshot?.nodes||[];
  const withTarget=items.map(r=>({run:r,target:reworkTarget(approvalNodeDef(r),nodesOf(r),r.workflowSnapshot)})).filter(x=>x.target);
  if(!withTarget.length)return toast(lfT('选中的运行都没有配置上游返工目标，只能逐条处理','None of the selected runs has an upstream step to send work back to — handle them one by one'),'err');
  const reason=await afPrompt({title:lfT(`批量退回 ${withTarget.length} 条`,`Send back ${withTarget.length} ${withTarget.length===1?'run':'runs'}`),message:lfT(`将把这些运行分别退回到各自配置的上游节点重做，并重置其下游；未配置返工目标的 ${items.length-withTarget.length} 条会跳过。请输入统一的返工原因：`,`Each run goes back to its own upstream step and has its downstream reset; ${items.length-withTarget.length} without a rework target will be skipped. Enter one reason for all of them:`),messageData:true,defaultValue:lfT('验证未通过，请上游修复后重新提交','Verification failed — fix it upstream and resubmit'),multiline:true,confirmText:lfT('批量退回','Send back')});
  if(reason===null||reason===undefined||!String(reason).trim())return;
  const rejected=[],failed=[];
  for(const {run,target} of withTarget){
    const nodeId=waitingNodeId(run);
    try{await api(`/api/runs/${encodeURIComponent(run.id)}/reject`,{method:'POST',body:JSON.stringify({nodeId,targetId:target.id,reason:String(reason).trim()})});rejected.push(approvalKey(run.id,nodeId))}
    catch(e){failed.push(approvalFailureLine(run,e))}
  }
  rejected.forEach(key=>approvalSelection().delete(key));
  await renderApprovals(false);
  if(state.drawerOpen&&state.issueDetailData?.issue)openIssueDetail(state.issueDetailData.issue.id,'sop');
  const skipped=items.length-withTarget.length;
  toast(lfT(`已退回 ${rejected.length} 条${skipped?`，跳过 ${skipped} 条（无返工目标）`:''}${failed.length?`，${failed.length} 条失败：${failed.slice(0,3).join('；')}`:''}`,
    `Sent back ${rejected.length} ${rejected.length===1?'run':'runs'}${skipped?`, skipped ${skipped} (no rework target)`:''}${failed.length?`, ${failed.length} failed: ${failed.slice(0,3).join('; ')}`:''}`),failed.length?'err':'ok',undefined,{data:true});
}
function bindApprovalBatch(){
  const host=$('#approvalBatch');if(!host)return;
  const selectAll=host.querySelector('[data-ap-select-all]');
  if(selectAll)selectAll.onchange=()=>{
    const selection=approvalSelection();
    (state.approvalItems||[]).filter(approvalSelectable).forEach(r=>{
      const key=approvalKey(r.id,waitingNodeId(r));
      if(selectAll.checked)selection.add(key);else selection.delete(key);
    });
    refreshApprovalBatchUI();
  };
  const approve=host.querySelector('[data-ap-batch-approve]');if(approve)approve.onclick=()=>batchApproveApprovals();
  const reject=host.querySelector('[data-ap-batch-reject]');if(reject)reject.onclick=()=>batchRejectApprovals();
}

// The decision / paused panels are shared with the issue drawer and run detail, so
// only the card shell changes here; #approvalsView CSS reorders their buttons.
function approvalCardHTML(r){
  const nodeId=waitingNodeId(r),node=r.workflowSnapshot?.nodes?.find(n=>n.id===nodeId);
  const task=(state.data.tasks||[]).find(t=>t.runId===r.id),issue=task&&(state.data.issues||[]).find(i=>i.id===task.issueId);
  const alignRun=r.workflowId==='scheduled-baseline-align'||r.workflowSnapshot?.id==='scheduled-baseline-align';
  const repoName=r.repository?.name;
  const title=alignRun
    ?`${repoName||lfT('定时任务','Scheduled task')} · ${lfT('确认对齐基线','Confirm baseline alignment')}`
    :issue?.title||workflowDisplayName(r.workflowSnapshot||{})||r.workflowId;
  const titleAttribute=issue?.title&&!alignRun?'data-i18n-data':'data-i18n-skip';
  const key=alignRun?'定时任务基线':issue?issueKeyFor(issue,(state.data.projects||[]).find(p=>p.id===issue.projectId)):'未关联需求';
  const keyHTML=issue&&!alignRun?`<code class="ap-key">${escapeHTML(key)}</code>`:`<span class="ap-key">${escapeHTML(key)}</span>`;
  const sep='<span class="ap-sep" aria-hidden="true">·</span>';
  const sideButton=issue?`<button class="button ghost small" data-open-issue="${escapeHTML(issue.id)}">打开需求</button>`:`<button class="button ghost small" data-open-logs="${escapeHTML(r.id)}">${alignRun?'查看对齐详情':'排查日志'}</button>`;
  const more=canDecideRun(r)?`<div class="ap-more"><button type="button" class="ap-more-toggle" data-ap-more title="更多操作" aria-label="更多操作" aria-haspopup="menu" aria-expanded="false">${huiIcon('more-horizontal')}</button><div class="ap-more-menu" role="menu" hidden><button type="button" class="ap-menu-item danger" role="menuitem" data-cancel-run="${escapeHTML(r.id)}">${huiIcon('close')}<span>取消流程</span></button></div></div>`:'';
  const decision=r.pauseRequested?(canDecideRun(r)?pausedRunPanelHTML(r):humanDecisionPanelHTML(r.id,nodeId,r.nodes?.[nodeId],node,r.workflowSnapshot?.nodes||[],r)):humanDecisionPanelHTML(r.id,nodeId,r.nodes?.[nodeId],node,r.workflowSnapshot?.nodes||[],r);
  const overdue=approvalOverdue(r,nodeId);
  const noteKey=`${approvalKey(r.id,nodeId)}:${r.nodes?.[nodeId]?.attempt??0}:${r.pauseRequested?'paused':'waiting'}`;
  const stepName=workflowStepDisplayName(r.workflowSnapshot,node);
  return `<div class="ap-card${approvalSelectable(r)&&approvalSelection().has(approvalKey(r.id,waitingNodeId(r)))?' is-selected':''}" data-ap-note-key="${escapeHTML(noteKey)}"><div class="ap-card-head">${approvalSelectBoxHTML(r)}<div class="ap-main"><div class="ap-head"><b ${titleAttribute}>${escapeHTML(title)}</b>${approvalStatusBadgeHTML(r.pauseRequested)}</div><div class="ap-meta">${keyHTML}${sep}${approvalStepMetaHTML(r.pauseRequested,stepName)}${sep}<span${overdue?' class="approval-overdue"':''} data-i18n-data>${waitingForText(r,nodeId)}</span></div></div><div class="ap-side">${sideButton}${!r.pauseRequested?refreshRunSOPButtonHTML(r):''}${more}</div></div>${decision?`<div class="ap-body">${decision}</div>`:''}</div>`;
}
function closeApprovalMoreMenus(except){
  document.querySelectorAll('#approvalsView .ap-more.is-open').forEach(more=>{
    if(more===except)return;
    more.classList.remove('is-open');
    more.querySelector('.ap-more-menu')?.setAttribute('hidden','');
    more.querySelector('[data-ap-more]')?.setAttribute('aria-expanded','false');
  });
}
let approvalMoreMenusBound=false;
function bindApprovalMoreMenus(host){
  host.querySelectorAll('[data-ap-more]').forEach(toggle=>toggle.onclick=()=>{
    const more=toggle.closest('.ap-more'),open=!more.classList.contains('is-open');
    closeApprovalMoreMenus(more);
    more.classList.toggle('is-open',open);
    more.querySelector('.ap-more-menu').hidden=!open;
    toggle.setAttribute('aria-expanded',String(open));
  });
  if(approvalMoreMenusBound)return;
  approvalMoreMenusBound=true;
  document.addEventListener('pointerdown',e=>{if(!(e.target instanceof Element)||!e.target.closest('#approvalsView .ap-more'))closeApprovalMoreMenus()});
  document.addEventListener('keydown',e=>{
    if(e.key!=='Escape')return;
    const open=document.querySelector('#approvalsView .ap-more.is-open');
    if(!open)return;
    const hadFocus=open.contains(document.activeElement);
    closeApprovalMoreMenus();
    if(hadFocus)open.querySelector('[data-ap-more]')?.focus();
  });
  document.addEventListener('scroll',e=>{if(!(e.target instanceof Element&&e.target.closest('.ap-more-menu')))closeApprovalMoreMenus()},true);
}
async function renderApprovals(background=false){
  if(!background){try{const ticket=issueSnapshotTicket(),[runs,tasks,issues]=await Promise.all([api('/api/runs'),api('/api/tasks'),api('/api/issues')]);applyIssueSnapshot(ticket,{runs,tasks,issues})}catch(e){toast(e.message,'err')}}
  const items=(await Promise.all(approvalItems().map(async summary=>{
    const cached=cachedRun(summary.id);
    if(cached?.workflowSnapshot?.id && (cached.artifacts?.length||0)===(summary.artifactCount||0) &&
      (!summary.artifactCount || cached.updatedAt===summary.updatedAt)){
      return {...cached,...summary,workflowSnapshot:cached.workflowSnapshot,artifacts:cached.artifacts};
    }
    try{
      const full=await api(`/api/runs/${encodeURIComponent(summary.id)}`,{silent:true});
      if(full?.id){
        const index=(state.data.runs||[]).findIndex(r=>r.id===full.id);
        if(index>=0)state.data.runs[index]=full;
        return full;
      }
    }catch(e){}
    return summary;
  }))).filter(r=>r.status==='waiting');
  $('#approvalLiveState').classList.toggle('active',items.length>0);
  const updated=$('#approvalLiveState [data-updated]');if(updated)updated.textContent=`更新于 ${new Date().toLocaleTimeString('zh-CN',{hour:'2-digit',minute:'2-digit'})}`;
  updateApprovalBadge();
  paintApprovalReminderButton();
  const overdue=items.filter(run=>approvalOverdue(run)).length;
  $('#approvalStats').innerHTML=`<span class="issue-stat"><b>${items.length}</b> 条待确认</span>${overdue?`<span class="issue-stat approval-overdue" data-i18n-data>${lfT(`${overdue} 条等待超过 1 小时`,`${overdue} waiting at least an hour`)}</span>`:''}`;
  state.approvalItems=items;pruneApprovalSelection(items);
  const batch=$('#approvalBatch');
  if(batch){batch.innerHTML=approvalBatchBarHTML(items);batch.hidden=!batch.innerHTML;bindApprovalBatch()}
  const host=$('#approvalList');
  const renderSig=JSON.stringify(items.map(r=>{const id=waitingNodeId(r),nr=id?r.nodes?.[id]:null;return [r.id,r.updatedAt,Boolean(r.pauseRequested),id||'',nr?.attempt||0,nr?.reworkCount||0,r.artifactCount||0,nr?.browserVerification?.qaStatus||'',nr?.status||''];}));
  if(background&&host.dataset.renderSig===renderSig&&host.querySelector('.ap-card'))return;
  host.dataset.renderSig=renderSig;
  const drafts=new Map();
  host.querySelectorAll('[data-ap-note-key]').forEach(card=>{
    const field=card.querySelector('[data-human-context]');
    if(field)drafts.set(card.dataset.apNoteKey,{
      value:field.value,focused:document.activeElement===field,
      start:field.selectionStart,end:field.selectionEnd,direction:field.selectionDirection
    });
  });
  host.innerHTML=items.map(approvalCardHTML).join('')||`<div class="approval-empty"><div class="empty-box"><span class="ap-empty-icon">${huiIcon('check')}</span><b>没有需要你拍板的需求</b><p>流程停在人工确认节点时会出现在这里。</p></div></div>`;
  host.querySelectorAll('[data-ap-note-key]').forEach(card=>{
    const draft=drafts.get(card.dataset.apNoteKey);
    const field=card.querySelector('[data-human-context]');
    if(!draft||!field)return;
    field.value=draft.value;
    if(draft.focused){
      field.focus({preventScroll:true});
      field.setSelectionRange(draft.start,draft.end,draft.direction);
    }
  });
  host.querySelectorAll('[data-open-issue]').forEach(b=>b.onclick=()=>openIssueDetail(b.dataset.openIssue,'sop'));
  host.querySelectorAll('[data-open-logs]').forEach(b=>b.onclick=()=>openRunFromId(b.dataset.openLogs,{forceRuns:true}));
  host.querySelectorAll('[data-cancel-run]').forEach(b=>b.onclick=()=>{closeApprovalMoreMenus();cancelRunFlow(b.dataset.cancelRun)});
  bindApprovalMoreMenus(host);
  host.querySelectorAll('[data-ap-select]').forEach(box=>{box.onchange=()=>{const key=approvalKey(box.dataset.apSelect,box.dataset.apNode);if(box.checked)approvalSelection().add(key);else approvalSelection().delete(key);refreshApprovalBatchUI()}});
  bindWaitingActions(host);
}
