// 需求文档中心：语雀式目录树 + 笔记页编辑，维护需求文档/版本/本期需求并派发 AI 实现。
(function () {
  const RD = {
    loaded: false,
    loading: false,
    projectId: '',
    tab: 'documents',
    docs: [],
    categories: [],
    iterations: [],
    versions: [],
    collapsed: {},
    search: '',
    focusSearch: false,
    selectedDocId: '',
    selectedDoc: null,
    form: null,
    selectedIterationId: '',
    iterationForm: null,
    showVersions: false,
    preview: false,
    error: '',
    busy: false,
    repoId: '',
    branch: '',
    branches: [],
    branchesRepo: '',
    branchesError: '',
    branchesLoading: false,
    editScope: '',
    referencePaths: '',
    dispatchNow: true,
    dispatchOpen: false,
    result: null,
  }
  let bound = false
  let toastEditor = null
  let toastEditorSyncing = false
  let toastEditorForm = null
  let treeClickTimer = null
  let treeDrag = null
  let treeDrop = null
  let treeDropEl = null
  let dispatchTriggerEl = null

  function root() { return document.getElementById('requirementsRoot') }
  function icon(name, cls) {
    const markup = typeof huiIcon === 'function'
      ? huiIcon(name, cls || '')
      : `<svg class="agent-icon harness-icon${cls ? ` ${cls}` : ''}" data-icon="${esc(name)}" width="14" height="14" aria-hidden="true" focusable="false"></svg>`
    return markup
  }
  function hydrateIcons(el) {
    const target = el || root()
    if (target) window.AgentFlowHarnessIcons?.hydrate?.(target)
  }
  function hasState() { return typeof state !== 'undefined' && !!state.data }
  function projects() { return (hasState() && state.data.projects) || [] }
  function repositories() { return (hasState() && state.data.repositories) || [] }
  function currentProject() { return projects().find((p) => p.id === RD.projectId) || projects()[0] || null }
  function projectRepos() { return repositories().filter((r) => r.projectId === RD.projectId) }
  function parseScope(text) {
    return String(text || '').split(/[\n\r,]+/).map((v) => v.trim().replace(/\\/g, '/').replace(/^\.\//, '').replace(/\/+$/, '')).filter(Boolean)
  }
  function parseReferencePaths(text) {
    return String(text || '').split(/[\n\r]+/).map((v) => v.trim()).filter(Boolean)
  }
  async function confirmDiscard(message) {
    if (!RD.form?.dirty) return true
    return await afConfirm({
      title: '放弃未保存修改',
      message: message || '当前需求文档有未保存修改，继续操作将丢失这些修改。',
      confirmText: '继续并放弃修改',
      danger: true,
    })
  }
  function ensureCatalog() {
    if (!hasState()) return Promise.resolve()
    state.data = state.data || {}
    const jobs = []
    if (!Array.isArray(state.data.projects)) jobs.push(api('/api/projects', { silent: true }).then((rows) => { state.data.projects = rows || [] }))
    if (!Array.isArray(state.data.repositories)) jobs.push(api('/api/repositories', { silent: true }).then((rows) => { state.data.repositories = rows || [] }))
    return Promise.all(jobs).catch(() => {})
  }
  function statusLabel(s) { return { draft: '草稿', published: '已发布', archived: '已归档' }[s] || s || '草稿' }
  function fmtTime(v) { if (!v) return '—'; try { return new Date(v).toLocaleString() } catch (_) { return String(v) } }
  function esc(v) { return typeof escapeHTML === 'function' ? escapeHTML(v) : String(v || '') }
  function docVersions(doc) {
    const list = Array.isArray(doc?.publishedVersions) && doc.publishedVersions.length ? doc.publishedVersions.slice() : []
    if (doc?.version && !list.includes(doc.version)) list.unshift(doc.version)
    return [...new Set(list)].sort((a, b) => b - a)
  }

  async function loadAll() {
    RD.loading = true
    RD.error = ''
    render()
    try {
      const q = RD.projectId ? `?projectId=${encodeURIComponent(RD.projectId)}` : ''
      const [d, it, c] = await Promise.all([
        api('/api/requirement-docs' + q, { silent: true }),
        api('/api/requirement-iterations' + q, { silent: true }),
        api('/api/requirement-doc-categories' + q, { silent: true }),
      ])
      RD.docs = Array.isArray(d?.documents) ? d.documents : []
      RD.iterations = Array.isArray(it?.iterations) ? it.iterations : []
      RD.categories = Array.isArray(c?.categories) ? c.categories : []
      if (RD.selectedDocId) {
        const found = RD.docs.find((x) => x.id === RD.selectedDocId)
        if (found) {
          if (!RD.form || !RD.form.dirty) {
            RD.selectedDoc = found
            RD.form = { title: found.title, categoryPath: found.categoryPath, content: found.content, changeNote: '', dirty: false }
          }
        } else {
          RD.selectedDocId = ''
          RD.selectedDoc = null
          RD.form = null
        }
      }
      if (RD.selectedDocId) await loadDocDetail(RD.selectedDocId, true)
      if (!RD.repoId || !projectRepos().some((r) => r.id === RD.repoId)) {
        const project = currentProject()
        RD.repoId = projectRepos().find((r) => r.id === project?.defaultRepositoryId)?.id || projectRepos()[0]?.id || ''
        RD.branch = ''
        RD.branches = []
        RD.branchesRepo = ''
      }
      RD.loaded = true
    } catch (err) {
      RD.error = err.message || '读取需求文档失败'
    } finally {
      RD.loading = false
    }
    render()
    if (RD.loaded && RD.repoId && !RD.branchesRepo && !RD.branchesLoading && !RD.branchesError) {
      void fetchBranches()
    }
  }

  async function loadDocDetail(id, preserveForm) {
    try {
      const data = await api(`/api/requirement-docs/${encodeURIComponent(id)}`, { silent: true })
      RD.selectedDoc = data.document || null
      RD.versions = Array.isArray(data.versions) ? data.versions : []
      if (!preserveForm || !RD.form) {
        const doc = RD.selectedDoc || {}
        RD.form = { title: doc.title || '', categoryPath: doc.categoryPath || '', content: doc.content || '', changeNote: '', dirty: false }
      }
    } catch (err) {
      RD.error = err.message || '读取需求文档失败'
    }
  }

  async function selectDoc(id) {
    const targetId = id || ''
    if (RD.selectedDocId === targetId && RD.form) return
    if (RD.form?.dirty) {
      const ok = await confirmDiscard(`当前文档「${RD.form.title || '未命名文档'}」有未保存修改，切换文档将丢失这些修改。`)
      if (!ok) return
    }
    RD.selectedDocId = targetId
    RD.showVersions = false
    RD.preview = false
    RD.form = null
    RD.versions = []
    RD.result = null
    RD.dispatchOpen = false
    if (RD.selectedDocId) {
      await loadDocDetail(RD.selectedDocId, false)
      RD.preview = Boolean(String(RD.form?.content || '').trim())
    } else {
      RD.selectedDoc = null
      RD.form = { title: '', categoryPath: '未分类', content: '', changeNote: '', dirty: false }
    }
    render()
  }

  async function selectIteration(id) {
    RD.selectedIterationId = id || ''
    RD.result = null
    if (!id) {
      RD.iterationForm = { id: '', name: '', period: '', scopeNotes: '', acceptance: '', items: [] }
    } else {
      const found = RD.iterations.find((x) => x.id === id)
      if (!found) { RD.selectedIterationId = ''; RD.iterationForm = null; render(); return }
      RD.iterationForm = { ...found, items: Array.isArray(found.items) ? found.items.map((x) => ({ ...x })) : [] }
    }
    render()
    if (RD.repoId && !RD.branchesRepo && !RD.branchesLoading) void fetchBranches()
  }

  async function fetchBranches() {
    if (!RD.repoId) { RD.branches = []; RD.branchesRepo = ''; RD.branch = ''; updateBranchControls(); return }
    if (RD.branchesRepo === RD.repoId && RD.branches.length) return
    RD.branchesLoading = true
    RD.branchesError = ''
    updateBranchControls()
    try {
      const data = await api(`/api/repositories/${encodeURIComponent(RD.repoId)}/branches`, { silent: true })
      RD.branches = Array.isArray(data?.branches) ? data.branches : []
      RD.branchesRepo = RD.repoId
      if (!RD.branch || !RD.branches.includes(RD.branch)) {
        RD.branch = (data?.defaultBranch && RD.branches.includes(data.defaultBranch) ? data.defaultBranch : (RD.branches[0] || ''))
      }
    } catch (err) {
      RD.branches = []
      RD.branchesRepo = RD.repoId
      RD.branchesError = err.message || '读取远程分支失败'
    } finally {
      RD.branchesLoading = false
      updateBranchControls()
    }
  }

  function normalizeCategoryPath(raw) {
    const parts = String(raw || '').replace(/\\/g, '/').split('/').map((s) => s.trim()).filter((s) => s && s !== '.' && s !== '..')
    return parts.length ? parts.join('/') : '未分类'
  }

  function sortOrderNumber(value) {
    const n = Number(value)
    return Number.isFinite(n) && n > 0 ? n : Number.MAX_SAFE_INTEGER
  }
  function compareTreeNode(a, b, nameKey) {
    const orderDiff = sortOrderNumber(a.sortOrder) - sortOrderNumber(b.sortOrder)
    if (orderDiff !== 0) return orderDiff
    return String(a[nameKey] || '').localeCompare(String(b[nameKey] || ''), 'zh')
  }
  function buildTree() {
    const rootNode = { name: '', path: '', children: [], docs: [] }
    const findChild = (node, name, path) => {
      let child = node.children.find((c) => c.name === name)
      if (!child) {
        child = { name, path, children: [], docs: [], sortOrder: 0 }
        node.children.push(child)
      }
      return child
    }
    const addPath = (raw) => {
      const parts = normalizeCategoryPath(raw).split('/')
      let node = rootNode
      let path = ''
      for (const part of parts) {
        path = path ? `${path}/${part}` : part
        node = findChild(node, part, path)
      }
      return node
    }
    for (const category of RD.categories || []) {
      const node = addPath(category.path)
      if (Number(category.sortOrder) > 0) node.sortOrder = Number(category.sortOrder)
    }
    for (const doc of RD.docs) addPath(doc.categoryPath || '未分类').docs.push(doc)
    const sortNode = (node) => {
      node.children.sort((a, b) => compareTreeNode(a, b, 'name'))
      node.docs.sort((a, b) => compareTreeNode(a, b, 'title'))
      node.children.forEach(sortNode)
    }
    sortNode(rootNode)
    return rootNode
  }
  function findTreeNode(node, path) {
    const target = normalizeCategoryPath(path)
    if (!node) return null
    if (node.path === target) return node
    for (const child of node.children || []) {
      const found = findTreeNode(child, target)
      if (found) return found
    }
    return null
  }
  function categoryLeafLocal(path) {
    const clean = normalizeCategoryPath(path)
    const idx = clean.lastIndexOf('/')
    return idx >= 0 ? clean.slice(idx + 1) : clean
  }
  function remapCategoryState(oldPath, newPath) {
    const from = normalizeCategoryPath(oldPath)
    const to = normalizeCategoryPath(newPath)
    if (from === to) return
    const remap = (value) => {
      const p = normalizeCategoryPath(value)
      if (p === from || p.startsWith(from + '/')) return to + p.slice(from.length)
      return value
    }
    if (RD.form) RD.form.categoryPath = remap(RD.form.categoryPath || '')
    if (RD.selectedDoc) RD.selectedDoc = { ...RD.selectedDoc, categoryPath: remap(RD.selectedDoc.categoryPath || '') }
    const nextCollapsed = {}
    for (const [key, value] of Object.entries(RD.collapsed)) nextCollapsed[remap(key)] = value
    RD.collapsed = nextCollapsed
  }

  function categoryPaths() {
    const set = new Set(['未分类'])
    for (const c of RD.categories || []) {
      const p = normalizeCategoryPath(c.path)
      const parts = p.split('/')
      for (let i = 1; i <= parts.length; i++) set.add(parts.slice(0, i).join('/'))
    }
    for (const d of RD.docs) {
      const p = normalizeCategoryPath(d.categoryPath)
      const parts = p.split('/')
      for (let i = 1; i <= parts.length; i++) set.add(parts.slice(0, i).join('/'))
    }
    return [...set].sort((a, b) => a.localeCompare(b, 'zh'))
  }

  function docsInCategory(path) {
    const prefix = normalizeCategoryPath(path)
    return RD.docs.filter((doc) => {
      const p = normalizeCategoryPath(doc.categoryPath)
      return p === prefix || p.startsWith(prefix + '/')
    })
  }

  function docLeafHTML(doc, depth) {
    const active = doc.id === RD.selectedDocId
    const versionText = doc.version ? `v${doc.version}` : '未发布'
    return `<button type="button" draggable="true" class="rd-leaf ${active ? 'is-active' : ''}" style="--rd-depth:${depth}" data-rd-doc="${esc(doc.id)}" data-rd-doc-path="${esc(doc.categoryPath || '未分类')}" title="${esc(doc.title)} · 双击重命名 · 拖拽移动/排序" aria-current="${active ? 'page' : 'false'}">
      <span class="rd-leaf-icon">${icon('doc')}</span>
      <span class="rd-leaf-name">${esc(doc.title || '未命名文档')}</span>
      <span class="rd-leaf-meta ${doc.dirty ? 'is-dirty' : ''}">${versionText}${doc.dirty ? ' ·' : ''}</span>
    </button>`
  }

  function treeHTML(node, depth) {
    let html = ''
    for (const child of node.children) {
      const collapsed = Boolean(RD.collapsed[child.path])
      const count = countDocs(child)
      html += `<div class="rd-folder" style="--rd-depth:${depth}">
        <div class="rd-folder-row" role="treeitem" draggable="${child.path === '未分类' ? 'false' : 'true'}" tabindex="0" aria-expanded="${collapsed ? 'false' : 'true'}" style="--rd-depth:${depth}" data-rd-folder="${esc(child.path)}" title="${esc(child.path)} · 双击重命名 · 拖拽移动/排序">
          <span class="rd-folder-icon">${icon('folder')}</span>
          <span class="rd-folder-name">${esc(child.name)}</span>
          <span class="rd-folder-count">${count}</span>
        </div>
        ${collapsed ? '' : `<div class="rd-folder-children">${treeHTML(child, depth + 1)}</div>`}
      </div>`
    }
    for (const doc of node.docs) html += docLeafHTML(doc, depth)
    return html
  }
  function countDocs(node) {
    let n = (node.docs || []).length
    for (const c of node.children || []) n += countDocs(c)
    return n
  }

  function docsTreeBodyHTML() {
    const kw = RD.search.trim().toLowerCase()
    if (kw) {
      const hits = RD.docs.filter((doc) => `${doc.title || ''} ${doc.categoryPath || ''} ${doc.content || ''}`.toLowerCase().includes(kw))
      return hits.length ? hits.map((doc) => docLeafHTML(doc, 0)).join('') : '<div class="rd-side-empty">没有匹配的需求文档</div>'
    }
    if (!RD.docs.length && !RD.categories.length) {
      return '<div class="rd-side-empty">还没有需求文档<br/><span>点击「新建」或「导入」开始整理需求</span></div>'
    }
    return treeHTML(buildTree(), 0)
  }

  function updateDocsTree() {
    const tree = root()?.querySelector('[data-rd-tree]')
    if (!tree) return
    tree.innerHTML = docsTreeBodyHTML()
    hydrateIcons(tree)
  }

  function docsSidebarHTML() {
    return `<div class="rd-side-head">
      <div class="rd-side-title"><b>文档目录</b><span class="hui-badge" data-size="sm" data-tone="muted">${RD.docs.length} 篇</span></div>
      <div class="rd-search-wrap">
        <span class="rd-search-icon">${icon('search')}</span>
        <input class="input rd-search-input" type="search" data-rd-search value="${esc(RD.search)}" placeholder="搜索标题、分类、正文…" aria-label="搜索需求文档" />
      </div>
      <div class="rd-side-actions">
        <button type="button" class="button hui-btn-soft small" data-rd-new-doc>${icon('plus')}新建文档</button>
        <button type="button" class="button ghost small" data-rd-new-category>${icon('folder')}新建分类</button>
        <button type="button" class="button ghost small" data-rd-import-trigger title="导入 Markdown 文件">${icon('download')}导入</button>
        <input type="file" accept=".md,.markdown,.txt" data-rd-import data-native hidden />
      </div>
    </div>
    <div class="rd-tree-scroll" role="tree" data-rd-tree>${docsTreeBodyHTML()}</div>
    <div class="rd-side-foot">${RD.docs.length} 篇文档 · ${categoryPaths().length} 个分类 · 右键目录/文档可管理</div>`
  }

  function iterationSidebarHTML() {
    const list = RD.iterations || []
    return `<div class="rd-side-head">
      <div class="rd-side-title"><b>本期需求</b><button type="button" class="button hui-btn-soft small" data-rd-new-iteration>${icon('plus')}新建</button></div>
    </div>
    <div class="rd-tree-scroll">
      ${list.length ? list.map((it) => `<button type="button" class="rd-leaf rd-iter-leaf ${it.id === RD.selectedIterationId ? 'is-active' : ''}" data-rd-iteration="${esc(it.id)}">
        <span class="rd-leaf-icon">${icon('doc')}</span>
        <span class="rd-leaf-name">${esc(it.name)}</span>
        <span class="rd-leaf-meta">${(it.items || []).length} 篇</span>
      </button>`).join('') : '<div class="rd-side-empty">还没有本期需求<br/><span>把本期要交付的文档版本组合起来</span></div>'}
    </div>
    <div class="rd-side-foot">${list.length} 个本期需求</div>`
  }

  function resultHTML() {
    if (!RD.result) return ''
    return `<div class="rd-result"><span class="hui-badge" data-size="sm" data-tone="${RD.result.error ? 'error' : 'success'}">${RD.result.error ? '派发失败' : '已派发'}</span><span>${esc(RD.result.error || (`需求 ID：${RD.result.issueId}${RD.result.runId ? ` · 运行 ID：${RD.result.runId}` : ''}`))}</span>${RD.result.issueId ? `<button type="button" class="button ghost small" data-rd-open-issues>${icon('send')}前往需求列表查看进度</button>` : ''}</div>`
  }

  function dispatchModalContentHTML() {
    const isDoc = RD.tab === 'documents'
    if (isDoc) {
      const doc = RD.selectedDoc || {}
      const ready = Boolean(doc.version > 0)
      return {
        eyebrow: 'REQUIREMENT → AI LOOP',
        title: '派发给 AI 实现',
        desc: ready
          ? (doc.dirty ? `将以已发布 v${doc.version} 派发（草稿修改未发布不生效）` : `使用已发布 v${doc.version}，人工验收通过后推送并创建 MR`)
          : '发布需求文档版本后，才可派发给 AI 实现。',
        dispatchable: ready,
        buttonAttr: 'data-rd-dispatch-doc',
        buttonLabel: '派发此需求文档',
        hint: !ready ? '请先发布需求文档版本后再派发。' : '',
      }
    }
    const form = RD.iterationForm || {}
    const ready = Boolean(form.id)
    return {
      eyebrow: 'ITERATION → AI LOOP',
      title: '派发本期需求给 AI 实现',
      desc: ready ? '人工验收通过后才会推送分支并创建 MR' : '请先保存本期需求后再派发。',
      dispatchable: ready,
      buttonAttr: 'data-rd-dispatch',
      buttonLabel: '派发本期需求给 AI 实现',
      hint: !ready ? '请先保存本期需求后再派发。' : '',
    }
  }

  function dispatchModalHTML() {
    const info = dispatchModalContentHTML()
    const busy = Boolean(RD.busy)
    return `<div id="rdDispatchModal" class="rd-modal" data-rd-dispatch-modal>
      <div class="rd-modal-backdrop" data-rd-dispatch-close></div>
      <div class="rd-modal-card" role="dialog" aria-modal="true" aria-labelledby="rdDispatchModalTitle" tabindex="-1">
        <header class="rd-modal-head">
          <div>
            <p class="rd-modal-eyebrow">${esc(info.eyebrow)}</p>
            <h2 id="rdDispatchModalTitle">${esc(info.title)}</h2>
            <p class="rd-modal-desc">${esc(info.desc)}</p>
          </div>
          <button type="button" class="hui-icon-btn" data-rd-dispatch-close aria-label="关闭派发弹窗">${icon('close')}</button>
        </header>
        <div class="rd-modal-body">
          ${info.dispatchable ? `${dispatchFieldsHTML()}
            <p class="rd-muted">使用「极简需求实现 LOOP」：需求实现 → 人工验收（展示需求版本/验收标准、AI 修改文件清单与 diff）→ 发起 MR → 交付；合并需人工确认，禁止自动合并到 test/dev/master。</p>
            <div class="rd-dispatch-foot">
              <label class="rd-check"><input class="hui-switch" type="checkbox" role="switch" data-rd-dispatch-now ${RD.dispatchNow ? 'checked' : ''} /><span>创建后立即派发</span></label>
              <button type="button" class="button primary" ${info.buttonAttr} ${busy ? 'disabled' : ''}>${busy ? '正在派发…' : `${icon('send')}${esc(info.buttonLabel)}`}</button>
            </div>
            ${info.hint ? `<p class="rd-muted">${esc(info.hint)}</p>` : ''}
            ${resultHTML()}` : `<p class="rd-muted rd-dispatch-empty">${esc(info.hint || info.desc)}</p>
            <div class="rd-modal-foot"><button type="button" class="button ghost" data-rd-dispatch-close>关闭</button></div>`}
        </div>
      </div>
    </div>`
  }

  function renderDispatchModal() {
    if (!RD.dispatchOpen) return
    const host = root()
    if (!host) return
    document.getElementById('rdDispatchModal')?.remove()
    host.insertAdjacentHTML('beforeend', dispatchModalHTML())
    hydrateIcons(document.getElementById('rdDispatchModal'))
  }

  function openDispatchModal(trigger) {
    RD.dispatchOpen = true
    RD.result = null
    dispatchTriggerEl = trigger || document.activeElement || null
    renderDispatchModal()
    document.querySelector('#rdDispatchModal [data-rd-repo], #rdDispatchModal .rd-modal-card')?.focus?.()
  }

  function closeDispatchModal() {
    RD.dispatchOpen = false
    document.getElementById('rdDispatchModal')?.remove()
    if (dispatchTriggerEl?.isConnected) dispatchTriggerEl.focus?.({ preventScroll: true })
    dispatchTriggerEl = null
  }

  function branchSelectOptionsHTML() {
    if (RD.branchesLoading) return '<option value="">正在读取远程分支…</option>'
    if (RD.branches.length) {
      return RD.branches.map((b) => `<option value="${esc(b)}" ${b === RD.branch ? 'selected' : ''}>${esc(b)}</option>`).join('')
    }
    return `<option value="">${esc(RD.branch || (RD.branchesError ? '读取远程分支失败' : '请选择或填写分支'))}</option>`
  }

  function dispatchFieldsHTML() {
    const repos = projectRepos()
    return `<div class="rd-dispatch-grid">
      <label><span>目标仓库</span><select class="select" data-rd-repo>${repos.length ? repos.map((r) => `<option value="${esc(r.id)}" ${r.id === RD.repoId ? 'selected' : ''}>${esc(r.name || r.id)}</option>`).join('') : '<option value="">当前项目暂无仓库</option>'}</select></label>
      <label><span>目标分支</span><select class="select" data-rd-branch ${RD.branchesLoading ? 'disabled' : ''}>${branchSelectOptionsHTML()}</select></label>
      <label class="rd-span-2"><span>目标分支（可直接输入）</span><div class="rd-inline"><input class="input" data-rd-branch-input value="${esc(RD.branch)}" placeholder="例如：test / dev / feature/xxx" /><button type="button" class="button ghost small" data-rd-refresh-branches ${RD.repoId && !RD.branchesLoading ? '' : 'disabled'}>${icon('refresh')}${RD.branchesLoading ? '读取中…' : '读取远程分支'}</button></div></label>
      <label class="rd-span-2"><span>允许修改的文件/目录（可选）</span><textarea class="textarea" rows="2" data-rd-edit-scope placeholder="每行一个相对路径或目录，例如 src/components/ColConfig/；留空不限制">${esc(RD.editScope)}</textarea></label>
      <label class="rd-span-2"><span>只读参考代码路径（本机绝对路径，可选）</span><textarea class="textarea" rows="2" data-rd-reference-paths placeholder="每行一个本机目录，例如 /mnt/d/workCode/backend 或 D:\workCode\backend">${esc(RD.referencePaths)}</textarea><small class="rd-field-hint">仅支持本机 WSL / Docker 沙箱：只读挂载到工作区，AI 只能读取，不能修改本地后端代码；远程执行机器会报错。</small></label>
    </div>
    <p class="rd-error-text" data-rd-branches-error role="alert" ${RD.branchesError ? '' : 'hidden'}>${esc(RD.branchesError || '')}</p>`
  }

  // Update only the branch controls after async branch loading so the editor,
  // dispatch panel stay open and the page scroll position never jumps.
  function updateBranchControls() {
    const host = root()
    if (!host) return
    host.querySelectorAll('[data-rd-branch]').forEach((select) => {
      select.innerHTML = branchSelectOptionsHTML()
      select.disabled = Boolean(RD.branchesLoading)
      if (RD.branch) select.value = RD.branch
    })
    host.querySelectorAll('[data-rd-refresh-branches]').forEach((btn) => {
      btn.disabled = !RD.repoId || Boolean(RD.branchesLoading)
      btn.innerHTML = `${icon('refresh')}${RD.branchesLoading ? '读取中…' : '读取远程分支'}`
      hydrateIcons(btn)
    })
    host.querySelectorAll('[data-rd-branches-error]').forEach((p) => {
      p.hidden = !RD.branchesError
      p.textContent = RD.branchesError || ''
    })
    const input = host.querySelector('[data-rd-branch-input]')
    if (input && document.activeElement !== input && input.value !== RD.branch) input.value = RD.branch
  }

  function versionsHTML(editing, doc, versions) {
    if (!RD.showVersions || !editing) return ''
    return `<div class="rd-versions-panel">
      <div class="rd-section-title">版本历史</div>
      ${versions.length ? versions.map((v) => `<div class="rd-version-row">
        <div><b>v${v.version}</b><span> · ${esc(v.changeNote || '未填写说明')}</span><small>${esc(fmtTime(v.createdAt))} · <code>${esc(String(v.contentHash || '').slice(0, 12))}</code></small></div>
        <div class="rd-row-actions"><button type="button" class="button ghost small" data-rd-view-version="${v.version}">载入编辑</button>${v.version !== doc.version ? `<button type="button" class="button ghost small" data-rd-restore-version="${v.version}" ${RD.busy ? 'disabled' : ''}>${icon('undo')}回滚为新版本</button>` : ''}</div>
      </div>`).join('') : '<p class="rd-muted">尚未发布过版本。发布后生成不可变快照，可被本期需求引用。</p>'}
    </div>`
  }

  function markdownToolbarHTML() {
    const btn = (action, label, title) => `<button type="button" class="rd-tool-btn" data-rd-md="${action}" title="${esc(title)}">${label}</button>`
    const sep = '<span class="rd-tool-sep" aria-hidden="true"></span>'
    return `<div class="rd-editor-toolbar" role="toolbar" aria-label="Markdown 编辑工具">
      ${btn('h1', 'H1', '一级标题')}
      ${btn('h2', 'H2', '二级标题')}
      ${btn('h3', 'H3', '三级标题')}
      ${sep}
      ${btn('bold', 'B', '加粗')}
      ${btn('italic', 'I', '斜体')}
      ${btn('strike', 'S', '删除线')}
      ${btn('inline-code', '`', '行内代码')}
      ${sep}
      ${btn('ul', '• 列表', '无序列表')}
      ${btn('ol', '1. 列表', '有序列表')}
      ${btn('task', '☑ 任务', '任务列表')}
      ${btn('quote', '❝ 引用', '引用')}
      ${sep}
      ${btn('code', '</> 代码块', '代码块')}
      ${btn('link', '链接', '插入链接')}
      ${btn('table', '表格', '插入表格')}
      ${btn('hr', '分隔线', '插入分隔线')}
      <span class="rd-tool-spacer"></span>
      <button type="button" class="rd-tool-btn rd-tool-image" data-rd-image-trigger title="上传图片">插入图片</button>
      <input type="file" accept="image/png,image/jpeg,image/webp,image/gif" multiple data-rd-image-input data-native hidden />
      <span class="rd-tool-tip">可拖拽 / 粘贴图片 · ${String(RD.form?.content || '').length} 字</span>
    </div>`
  }

  function docEditorHTML() {
    if (!RD.form) {
      return `<div class="rd-empty-page">
        <div class="rd-empty-art">${icon('doc')}</div>
        <b>选择或新建一篇需求文档</b>
        <p>左侧按树级分类维护需求文档，支持 Markdown 与图片。<br/>每篇文档可发布不可变版本，再组合进「本期需求」派发给 AI。</p>
        <button type="button" class="button primary" data-rd-new-doc>${icon('plus')}新建需求文档</button>
      </div>`
    }
    const editing = Boolean(RD.selectedDocId)
    const doc = RD.selectedDoc || {}
    const versions = RD.versions || []
    const statusTone = doc.status === 'published' && !doc.dirty ? 'success' : 'warn'
    const paths = categoryPaths()
    const currentCategory = normalizeCategoryPath(RD.form.categoryPath || '未分类')
    const categoryOptions = paths.includes(currentCategory) ? paths : [currentCategory, ...paths]
    return `<article class="rd-page">
      <div class="rd-page-bar">
        <div class="rd-crumb"><span>需求文档</span>${RD.form.categoryPath ? `<i>/</i><span>${esc(RD.form.categoryPath)}</span>` : ''}${editing ? `<i>/</i><b>${esc(doc.title || '未命名')}</b>` : '<i>/</i><b>新建文档</b>'}</div>
        <div class="rd-page-actions">
          <span class="hui-badge" data-size="sm" data-tone="accent" title="所见即所得，可随时切换源码模式">所见即所得</span>
          <button type="button" class="button ghost small" data-rd-save ${RD.busy ? 'disabled' : ''}>${icon('save')}保存草稿</button>
          <button type="button" class="button primary small" data-rd-publish ${RD.busy ? 'disabled' : ''}>${icon('send')}发布版本</button>
          ${editing ? `<button type="button" class="button hui-btn-soft small" data-rd-open-dispatch-doc title="在弹窗中配置并派发给 AI 实现">${icon('send')}派发给 AI</button><button type="button" class="button ghost small" data-rd-versions>${icon('history')}${RD.showVersions ? '收起版本历史' : '版本历史'}</button><button type="button" class="button danger-outline small" data-rd-delete-doc>${icon('trash')}删除</button>` : ''}
        </div>
      </div>
      <div class="rd-page-scroll">
        <div class="rd-page-body">
          <input class="input rd-title-input" data-rd-field="title" value="${esc(RD.form.title || '')}" placeholder="输入文档标题…" autocomplete="off" aria-label="文档标题" />
          <div class="rd-meta-row">
            <select class="select rd-meta-input" data-rd-field="categoryPath" aria-label="文档分类">${categoryOptions.map((p) => `<option value="${esc(p)}" ${p === currentCategory ? 'selected' : ''}>${esc(p)}</option>`).join('')}</select>
            ${editing ? `<span class="hui-badge" data-size="sm" data-tone="${statusTone}">${esc(statusLabel(doc.status))}${doc.version ? ` · v${doc.version}` : ''}${doc.dirty ? ' · 有未发布修改' : ''}</span>` : '<span class="hui-badge" data-size="sm" data-tone="neutral">新文档</span>'}
            ${editing ? `<span class="rd-muted">最后更新 ${esc(fmtTime(doc.updatedAt))}</span>` : ''}
          </div>
          <div class="rd-toast-editor-shell" data-rd-editor-wrap>
            <div class="rd-toast-editor" data-rd-toast-editor></div>
          </div>
          <div class="rd-editor-foot">
            <span>所见即所得编辑 · 支持 Markdown 快捷输入、工具栏、粘贴 / 拖拽图片</span>
            <span class="rd-tool-tip">${String(RD.form.content || '').length} 字</span>
          </div>
          <div class="rd-change-row">
            <span>版本说明</span>
            <input class="input rd-meta-input" data-rd-field="changeNote" value="${esc(RD.form.changeNote || '')}" placeholder="发布版本时记录，例如：补充字段权限与验收标准" aria-label="版本说明" />
          </div>
          ${RD.form.dirty ? `<p class="rd-muted rd-dirty-tip" role="status">${icon('info')}当前内容有未保存修改。</p>` : ''}
          ${versionsHTML(editing, doc, versions)}
        </div>
      </div>
    </article>`
  }

  function iterationEditorHTML() {
    const form = RD.iterationForm
    if (!form) {
      return `<div class="rd-empty-page">
        <div class="rd-empty-art">${icon('doc')}</div>
        <b>选择或新建本期需求</b>
        <p>把这一期要交付的需求文档版本组合起来，写清范围与验收标准，<br/>再派发给 AI 按需求实现。</p>
        <button type="button" class="button primary" data-rd-new-iteration>${icon('plus')}新建本期需求</button>
      </div>`
    }
    const editId = form.id || ''
    const itemsByDoc = new Map((form.items || []).map((x) => [x.docId, x]))
    const publishedDocs = RD.docs.filter((d) => d.version > 0)
    return `<article class="rd-page">
      <div class="rd-page-bar">
        <div class="rd-crumb"><span>本期需求</span><i>/</i><b>${esc(form.name || '新建本期需求')}</b></div>
        <div class="rd-page-actions">
          <button type="button" class="button primary small" data-rd-save-iteration ${RD.busy ? 'disabled' : ''}>${icon('save')}保存本期需求</button>
          ${editId ? `<button type="button" class="button hui-btn-soft small" data-rd-open-dispatch-iteration title="在弹窗中配置并派发给 AI 实现">${icon('send')}派发给 AI</button><button type="button" class="button danger-outline small" data-rd-delete-iteration>${icon('trash')}删除</button>` : ''}
        </div>
      </div>
      <div class="rd-page-scroll">
        <div class="rd-page-body">
          <input class="input rd-title-input" data-rd-iter-field="name" value="${esc(form.name || '')}" placeholder="本期需求名称，例如：财务十四期-组装拆卸单优化" aria-label="本期需求名称" />
          <div class="rd-meta-row"><input class="input rd-meta-input" data-rd-iter-field="period" value="${esc(form.period || '')}" placeholder="周期 / 版本，例如：2026-12 / 财务十四期" aria-label="周期或版本" /></div>
          <section class="rd-note-section">
            <h3>本期范围说明</h3>
            <textarea class="textarea rd-note-textarea compact" rows="4" data-rd-iter-field="scopeNotes" placeholder="本期只处理哪些页面、模块、边界，不需要改什么">${esc(form.scopeNotes || '')}</textarea>
          </section>
          <section class="rd-note-section">
            <h3>本期验收标准</h3>
            <textarea class="textarea rd-note-textarea compact" rows="4" data-rd-iter-field="acceptance" placeholder="逐条写清可验收的标准，AI 会按此实现并在验收页展示">${esc(form.acceptance || '')}</textarea>
          </section>
          <section class="rd-note-section">
            <h3>引用需求文档版本</h3>
            ${publishedDocs.length ? `<div class="rd-doc-picks">${publishedDocs.map((doc) => {
              const picked = itemsByDoc.get(doc.id)
              const version = picked?.version || doc.version
              const versionList = docVersions(doc)
              return `<div class="rd-doc-pick ${picked ? 'is-picked' : ''}">
                <label><input type="checkbox" data-rd-iter-doc="${esc(doc.id)}" ${picked ? 'checked' : ''} /><span><b>${esc(doc.title)}</b><small>${esc(doc.categoryPath || '未分类')}${doc.dirty ? ' · 有未发布草稿' : ''}</small></span></label>
                ${picked ? `<select class="select rd-version-select" data-rd-iter-version="${esc(doc.id)}" aria-label="引用版本">${versionList.map((v) => `<option value="${v}" ${Number(version) === Number(v) ? 'selected' : ''}>v${v}</option>`).join('')}</select>` : ''}
              </div>`
            }).join('')}</div>` : '<p class="rd-muted">暂无可引用的已发布需求文档。请先在「文档」中发布版本。</p>'}
          </section>
        </div>
      </div>
    </article>`
  }

  function destroyRequirementEditor() {
    if (toastEditor) {
      if (RD.form && toastEditorForm === RD.form) {
        try {
          const markdown = toastEditor.getMarkdown()
          if (RD.form.content !== markdown) {
            RD.form.content = markdown
            RD.form.dirty = true
          }
        } catch (_) {}
      }
      try { toastEditor.destroy() } catch (_) {}
      toastEditor = null
    }
    toastEditorForm = null
    toastEditorSyncing = false
  }

  async function uploadRequirementImageFile(file) {
    if (!file) throw new Error('请选择图片')
    if (Number(file.size) > 10 * 1024 * 1024) throw new Error('图片大小不能超过 10 MB')
    const form = new FormData()
    form.append('file', file, file.name || 'image.png')
    if (RD.projectId) form.append('projectId', RD.projectId)
    if (RD.selectedDocId) form.append('docId', RD.selectedDocId)
    return api('/api/requirement-doc-images', { method: 'POST', body: form })
  }

  function mountRequirementEditor() {
    destroyRequirementEditor()
    const host = root()?.querySelector('[data-rd-toast-editor]')
    if (!host || !RD.form || RD.tab !== 'documents') return
    if (typeof toastui === 'undefined' || !toastui.Editor) {
      host.innerHTML = `<textarea class="textarea rd-note-textarea" data-rd-field="content" rows="22" spellcheck="false" placeholder="Markdown 编辑器加载失败，已回退为源码编辑">${esc(RD.form.content || '')}</textarea>`
      return
    }
    const dark = document.documentElement?.dataset?.theme === 'dark' || document.documentElement?.classList?.contains('dark')
    try {
      toastEditorSyncing = true
      toastEditor = new toastui.Editor({
        el: host,
        height: '560px',
        initialEditType: 'wysiwyg',
        previewStyle: 'vertical',
        initialValue: RD.form.content || '',
        usageStatistics: false,
        language: 'zh-CN',
        theme: dark ? 'dark' : 'light',
        placeholder: '开始写需求文档，支持 Markdown 与图片…',
        addImageBlobHook: async (blob, callback) => {
          try {
            const file = blob instanceof File ? blob : new File([blob], 'image.png', { type: blob.type || 'image/png' })
            const res = await uploadRequirementImageFile(file)
            callback(res.url, String(res.name || 'image').replace(/]/g, ''))
          } catch (err) {
            toast(err.message || '图片上传失败', 'err')
          }
        },
      })
      host.querySelectorAll('.toastui-editor-contents').forEach((node) => node.classList.add('markdown-body'))
      const editor = toastEditor
      toastEditorForm = RD.form
      editor.on('change', () => {
        if (!RD.form || editor !== toastEditor || toastEditorSyncing) return
        const markdown = editor.getMarkdown()
        if (RD.form.content !== markdown) {
          RD.form.content = markdown
          RD.form.dirty = true
        }
        updateRequirementEditorTip()
      })
    } catch (err) {
      toast(err.message || 'Markdown 编辑器初始化失败', 'err')
      host.innerHTML = `<textarea class="textarea rd-note-textarea" data-rd-field="content" rows="22" spellcheck="false">${esc(RD.form.content || '')}</textarea>`
    } finally {
      toastEditorSyncing = false
    }
  }

  function render() {
    const box = root()
    if (!box) return
    destroyRequirementEditor()
    closeContextMenu()
    if (RD.dispatchOpen) {
      RD.dispatchOpen = false
      document.getElementById('rdDispatchModal')?.remove()
    }
    const project = currentProject()
    box.innerHTML = `<div class="rd-shell">
      <header class="rd-topbar">
        <div class="rd-brand"><b>需求文档</b></div>
        <div class="rd-segmented" role="tablist" aria-label="需求文档视图">
          <button type="button" role="tab" class="${RD.tab === 'documents' ? 'is-active' : ''}" data-rd-tab="documents">文档</button>
          <button type="button" role="tab" class="${RD.tab === 'iterations' ? 'is-active' : ''}" data-rd-tab="iterations">本期需求</button>
        </div>
        <div class="rd-top-right"><span class="hui-badge" data-size="sm" data-tone="neutral">${esc(project?.name || project?.id || '未选择项目')}</span><button type="button" class="button ghost small" data-rd-refresh ${RD.loading ? 'disabled' : ''}>${icon('refresh')}${RD.loading ? '加载中…' : '刷新'}</button></div>
      </header>
      ${RD.error ? `<p class="rd-error-text" role="alert">${esc(RD.error)}</p>` : ''}
      <div class="rd-workspace ${RD.tab === 'documents' ? 'rd-ws-docs' : 'rd-ws-iter'}">
        <aside class="rd-sidebar">${RD.tab === 'documents' ? docsSidebarHTML() : iterationSidebarHTML()}</aside>
        <main class="rd-main">${RD.loading && !RD.loaded ? '<div class="rd-empty-page"><p class="rd-muted">正在加载需求文档…</p></div>' : (RD.tab === 'documents' ? docEditorHTML() : iterationEditorHTML())}</main>
      </div>
    </div>`
    hydrateIcons(box)
    if (RD.tab === 'documents' && RD.form) mountRequirementEditor()
    if (RD.focusSearch) {
      RD.focusSearch = false
      const input = box.querySelector('[data-rd-search]')
      if (input) { input.focus(); input.setSelectionRange(input.value.length, input.value.length) }
    }
  }

  async function saveDoc(publishAfter) {
    if (RD.busy || !RD.form) return
    if (toastEditor) RD.form.content = toastEditor.getMarkdown()
    if (!String(RD.form.title || '').trim()) { toast('请填写需求文档标题', 'info'); return }
    RD.busy = true
    const changeNote = String(RD.form.changeNote || '').trim()
    render()
    try {
      const doc = await api('/api/requirement-docs', {
        method: RD.selectedDocId ? 'PUT' : 'POST',
        body: JSON.stringify({
          id: RD.selectedDocId || undefined,
          projectId: RD.projectId,
          categoryPath: RD.form.categoryPath,
          title: RD.form.title,
          content: RD.form.content,
          status: RD.selectedDoc?.status || 'draft',
        }),
      })
      RD.selectedDocId = doc.id
      RD.selectedDoc = doc
      RD.form = { title: doc.title, categoryPath: doc.categoryPath, content: doc.content, changeNote, dirty: false }
      if (publishAfter) {
        const res = await api(`/api/requirement-docs/${encodeURIComponent(doc.id)}/publish`, { method: 'POST', body: JSON.stringify({ content: doc.content, changeNote }) })
        RD.selectedDoc = res.document
        RD.form = { title: res.document.title, categoryPath: res.document.categoryPath, content: res.document.content, changeNote: '', dirty: false }
        toast(`已发布 v${res.version?.version || res.document.version}`, 'ok')
      } else {
        toast('需求文档草稿已保存', 'ok')
      }
      await loadAll()
    } catch (err) {
      toast(err.message || '保存需求文档失败', 'err')
    } finally {
      RD.busy = false
      render()
    }
  }

  async function saveIteration() {
    if (RD.busy || !RD.iterationForm) return
    const form = RD.iterationForm
    if (!String(form.name || '').trim()) { toast('请填写本期需求名称', 'info'); return }
    RD.busy = true
    render()
    try {
      const saved = await api('/api/requirement-iterations', {
        method: form.id ? 'PUT' : 'POST',
        body: JSON.stringify({
          id: form.id || undefined,
          projectId: RD.projectId,
          name: form.name,
          period: form.period,
          scopeNotes: form.scopeNotes,
          acceptance: form.acceptance,
          items: (form.items || []).map((x) => ({ docId: x.docId, version: x.version })),
          status: 'active',
        }),
      })
      RD.selectedIterationId = saved.id
      RD.iterationForm = { ...saved, items: Array.isArray(saved.items) ? saved.items.map((x) => ({ ...x })) : [] }
      toast('本期需求已保存', 'ok')
      await loadAll()
    } catch (err) {
      toast(err.message || '保存本期需求失败', 'err')
    } finally {
      RD.busy = false
      render()
    }
  }

  async function dispatchIssueForRequirement(payloadTitle, description, requirementFields, versionLabel, okMessage) {
    if (RD.busy) return
    if (!RD.repoId) { toast('请选择目标仓库', 'info'); return }
    const branch = String(RD.branch || '').trim()
    if (!branch) { toast('请选择或填写目标分支', 'info'); return }
    RD.busy = true
    RD.result = null
    renderDispatchModal()
    try {
      const issue = await api('/api/issues', {
        method: 'POST',
        body: JSON.stringify({
          projectId: RD.projectId,
          title: `[需求实现] ${payloadTitle}`,
          description,
          kind: 'requirement',
          repositoryId: RD.repoId,
          workflowId: 'requirement-quick',
          targetBranch: branch,
          mergePolicy: 'mr_only',
          editScope: parseScope(RD.editScope),
          referencePaths: parseReferencePaths(RD.referencePaths),
          requirementTitle: payloadTitle,
          requirementVersionLabel: versionLabel,
          ...requirementFields,
          source: 'local',
        }),
      })
      let runId = ''
      if (RD.dispatchNow) {
        const task = await api(`/api/issues/${encodeURIComponent(issue.id)}/dispatch`, { method: 'POST', body: '{}' })
        runId = task?.runId || ''
      }
      RD.result = { issueId: issue.id, runId, error: '' }
      toast(RD.dispatchNow ? okMessage : '已创建需求任务', 'ok')
      if (typeof refreshIssues === 'function') refreshIssues().catch(() => {})
    } catch (err) {
      RD.result = { issueId: '', runId: '', error: err.message || '派发失败' }
      toast(RD.result.error, 'err')
    } finally {
      RD.busy = false
      renderDispatchModal()
    }
  }

  async function dispatchIteration() {
    if (!RD.iterationForm?.id) return
    const form = RD.iterationForm
    const docsLine = (form.items || []).map((x) => `- ${x.categoryPath || '未分类'}/${x.docTitle || x.docId} v${x.version}`).join('\n')
    const description = [
      `按本期需求「${form.name}」实现代码，需求文档快照已随任务提供给 AI。`,
      form.period ? `周期/版本：${form.period}` : '',
      docsLine ? `引用需求文档：\n${docsLine}` : '',
      form.scopeNotes ? `本期范围说明：${form.scopeNotes}` : '',
      form.acceptance ? `本期验收标准：${form.acceptance}` : '',
    ].filter(Boolean).join('\n\n')
    const versionLabel = (form.items || []).map((x) => `${x.docTitle || x.docId} v${x.version}`).join('、')
    await dispatchIssueForRequirement(form.name, description, { requirementIterationId: form.id }, versionLabel, '已将本期需求派发给 AI 实现')
  }

  async function dispatchDoc() {
    if (!RD.selectedDocId || !RD.selectedDoc) return
    const doc = RD.selectedDoc
    if (!doc.version) { toast('请先发布需求文档版本再派发', 'info'); return }
    const description = [
      `按需求文档「${doc.title}」v${doc.version} 实现代码，需求文档快照已随任务提供给 AI。`,
      `分类：${doc.categoryPath || '未分类'}`,
      doc.dirty ? `注意：当前草稿有未发布修改，本次派发使用已发布的 v${doc.version} 版本。` : '',
    ].filter(Boolean).join('\n\n')
    await dispatchIssueForRequirement(doc.title, description, { requirementDocId: doc.id, requirementVersion: doc.version }, `v${doc.version}`, '已将该需求文档派发给 AI 实现')
  }

  function closeContextMenu() {
    const existing = document.getElementById('rdContextMenu')
    if (existing) existing.remove()
  }

  function openContextMenu(event, items) {
    event.preventDefault()
    event.stopPropagation()
    closeContextMenu()
    const menu = document.createElement('div')
    menu.id = 'rdContextMenu'
    menu.className = 'issue-action-popover rd-context-menu'
    menu.setAttribute('role', 'menu')
    menu.style.visibility = 'hidden'
    for (const item of items || []) {
      if (!item) continue
      if (item.sep) {
        const sep = document.createElement('span')
        sep.className = 'rd-context-sep'
        sep.setAttribute('role', 'separator')
        menu.appendChild(sep)
        continue
      }
      const btn = document.createElement('button')
      btn.type = 'button'
      btn.className = 'issue-popover-item' + (item.danger ? ' danger' : '')
      btn.setAttribute('role', 'menuitem')
      btn.innerHTML = `${icon(item.icon || 'doc', 'popover-icon')}<span>${esc(item.label)}</span>`
      btn.addEventListener('click', (ev) => {
        ev.preventDefault()
        ev.stopPropagation()
        closeContextMenu()
        Promise.resolve(typeof item.action === 'function' ? item.action() : undefined).catch((err) => toast(err?.message || '操作失败', 'err'))
      })
      menu.appendChild(btn)
    }
    menu.addEventListener('keydown', (ev) => {
      const buttons = [...menu.querySelectorAll('button:not(:disabled)')]
      if (!buttons.length) return
      if (ev.key === 'Escape') { ev.preventDefault(); closeContextMenu(); return }
      if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(ev.key)) return
      ev.preventDefault()
      const current = buttons.indexOf(document.activeElement)
      const next = ev.key === 'Home' ? 0 : ev.key === 'End' ? buttons.length - 1 : (current + (ev.key === 'ArrowUp' ? -1 : 1) + buttons.length) % buttons.length
      buttons[next]?.focus({ preventScroll: true })
    })
    document.body.appendChild(menu)
    hydrateIcons(menu)
    const rect = menu.getBoundingClientRect()
    const x = Math.max(8, Math.min(event.clientX, window.innerWidth - rect.width - 8))
    const y = Math.max(8, Math.min(event.clientY, window.innerHeight - rect.height - 8))
    menu.style.left = `${x}px`
    menu.style.top = `${y}px`
    menu.style.visibility = 'visible'
    menu.querySelector('button:not(:disabled)')?.focus({ preventScroll: true })
  }

  function expandCategoryPath(path) {
    const parts = normalizeCategoryPath(path).split('/')
    let accum = ''
    for (const part of parts) {
      accum = accum ? `${accum}/${part}` : part
      RD.collapsed[accum] = false
    }
  }

  function categoryParent(path) {
    const clean = normalizeCategoryPath(path)
    const idx = clean.lastIndexOf('/')
    return idx > 0 ? clean.slice(0, idx) : ''
  }

  function handleRequirementContextMenu(event) {
    const host = event.target.closest?.('#requirementsRoot')
    if (!host) return
    const folder = event.target.closest('[data-rd-folder]')
    if (folder) {
      const path = folder.dataset.rdFolder
      openContextMenu(event, [
        { label: '新建文档', icon: 'plus', action: () => startNewDocInFolder(path) },
        { label: '新建子分类', icon: 'folder', action: () => createCategory(path) },
        { sep: true },
        { label: '重命名分类', icon: 'edit', action: () => renameCategory(path) },
        { label: '复制分类路径', icon: 'copy', action: () => copyRequirementText(path, '分类路径已复制') },
        { label: '删除分类', icon: 'trash', danger: true, action: () => deleteCategory(path) },
      ])
      return
    }
    const docEl = event.target.closest('[data-rd-doc]')
    if (docEl) {
      const id = docEl.dataset.rdDoc
      const doc = RD.docs.find((x) => x.id === id)
      const path = docEl.dataset.rdDocPath || doc?.categoryPath || '未分类'
      openContextMenu(event, [
        { label: '打开文档', icon: 'doc', action: () => selectDoc(id) },
        { label: '重命名文档', icon: 'edit', action: () => renameDoc(id, doc?.title) },
        { label: '移动到分类', icon: 'swap', action: () => moveDoc(id, path) },
        { label: '复制文档标题', icon: 'copy', action: () => copyRequirementText(doc?.title || '', '文档标题已复制') },
        { sep: true },
        { label: '删除文档', icon: 'trash', danger: true, action: () => deleteDocById(id, doc?.title) },
      ])
      return
    }
    if (event.target.closest('[data-rd-tree]')) {
      openContextMenu(event, [
        { label: '新建文档', icon: 'plus', action: () => startNewDocInFolder('未分类') },
        { label: '新建分类', icon: 'folder', action: () => createCategory('') },
        { sep: true },
        { label: '刷新文档树', icon: 'refresh', action: () => loadAll() },
      ])
    }
  }

  async function copyRequirementText(text, okMessage) {
    const value = String(text || '').trim()
    if (!value) return toast('没有可复制的内容', 'info')
    try {
      await navigator.clipboard.writeText(value)
      toast(okMessage || '已复制', 'ok')
    } catch (_) {
      toast('复制失败，请手动复制', 'err')
    }
  }

  async function startNewDocInFolder(folderPath) {
    if (RD.form?.dirty) {
      const ok = await confirmDiscard(`当前文档「${RD.form.title || '未命名文档'}」有未保存修改，新建文档将丢失这些修改。`)
      if (!ok) return
    }
    RD.tab = 'documents'
    RD.selectedDocId = ''
    RD.selectedDoc = null
    RD.preview = false
    RD.showVersions = false
    RD.versions = []
    RD.result = null
    RD.dispatchOpen = false
    const categoryPath = normalizeCategoryPath(folderPath || '未分类')
    RD.form = { title: '', categoryPath, content: '', changeNote: '', dirty: false }
    expandCategoryPath(categoryPath)
    render()
    setTimeout(() => root()?.querySelector('[data-rd-field="title"]')?.focus(), 0)
  }

  async function createCategory(parentPath) {
    const name = await afPrompt({
      title: parentPath ? '新建子分类' : '新建分类',
      message: parentPath ? `在「${parentPath}」下新建子分类：` : '新建顶级分类名称：',
      defaultValue: '',
      confirmText: '创建',
    })
    if (name === null || name === undefined) return
    const clean = String(name).trim()
    if (!clean) return toast('请输入分类名称', 'info')
    if (/[\\/]/.test(clean)) return toast('分类名称不能包含 / 或 \\', 'err')
    const parent = parentPath ? normalizeCategoryPath(parentPath) : ''
    try {
      await api('/api/requirement-doc-categories', {
        method: 'POST',
        body: JSON.stringify({ projectId: RD.projectId, parentPath: parent, name: clean }),
      })
      if (parent) expandCategoryPath(parent)
      expandCategoryPath(parent ? `${parent}/${clean}` : clean)
      toast('分类已创建', 'ok')
      await loadAll()
    } catch (err) {
      toast(err.message || '创建分类失败', 'err')
    }
  }

  async function renameCategory(path) {
    const oldPath = normalizeCategoryPath(path)
    const current = oldPath.split('/').pop() || oldPath
    const name = await afPrompt({
      title: '重命名分类',
      message: `请输入「${oldPath}」的新名称（子分类与文档路径会一起更新）：`,
      defaultValue: current,
      confirmText: '重命名',
    })
    if (name === null || name === undefined) return
    const clean = String(name).trim()
    if (!clean || clean === current) return
    if (/[\\/]/.test(clean)) return toast('分类名称不能包含 / 或 \\', 'err')
    try {
      const res = await api('/api/requirement-doc-categories', {
        method: 'PUT',
        body: JSON.stringify({ projectId: RD.projectId, path: oldPath, name: clean }),
      })
      const newPath = res?.path || (categoryParent(oldPath) ? `${categoryParent(oldPath)}/${clean}` : clean)
      remapCategoryState(oldPath, newPath)
      expandCategoryPath(newPath)
      toast('分类已重命名', 'ok')
      await loadAll()
    } catch (err) {
      toast(err.message || '重命名分类失败', 'err')
    }
  }

  async function deleteCategory(path) {
    const oldPath = normalizeCategoryPath(path)
    const docs = docsInCategory(oldPath)
    const target = categoryParent(oldPath) || '未分类'
    const message = docs.length
      ? `确定删除分类「${oldPath}」？其下 ${docs.length} 篇文档会移到「${target}」，子分类会一并删除，文档内容和版本历史不会丢失。`
      : `确定删除分类「${oldPath}」？其下子分类会一并删除。`
    const ok = await afConfirm({ title: '删除分类', message, confirmText: '删除分类', danger: true })
    if (!ok) return
    try {
      const res = await api(`/api/requirement-doc-categories?projectId=${encodeURIComponent(RD.projectId)}&path=${encodeURIComponent(oldPath)}`, { method: 'DELETE' })
      const remap = (value) => {
        const p = normalizeCategoryPath(value)
        if (p === oldPath || p.startsWith(oldPath + '/')) return target
        return value
      }
      if (RD.form) RD.form.categoryPath = remap(RD.form.categoryPath || '')
      if (RD.selectedDoc) RD.selectedDoc = { ...RD.selectedDoc, categoryPath: remap(RD.selectedDoc.categoryPath || '') }
      for (const key of Object.keys(RD.collapsed)) {
        const p = normalizeCategoryPath(key)
        if (p === oldPath || p.startsWith(oldPath + '/')) delete RD.collapsed[key]
      }
      toast(`分类已删除${res?.movedDocs ? `，${res.movedDocs} 篇文档已移到「${res.targetPath || target}」` : ''}`, 'ok')
      await loadAll()
    } catch (err) {
      toast(err.message || '删除分类失败', 'err')
    }
  }

  async function renameDoc(id, fallbackTitle) {
    let current = fallbackTitle || ''
    try {
      const data = await api(`/api/requirement-docs/${encodeURIComponent(id)}`, { silent: true })
      if (data?.document?.title) current = data.document.title
    } catch (_) {}
    const title = await afPrompt({
      title: '重命名文档',
      message: '请输入新的文档标题：',
      defaultValue: current,
      confirmText: '重命名',
    })
    if (title === null || title === undefined) return
    const clean = String(title).trim()
    if (!clean || clean === current) return
    try {
      await api(`/api/requirement-docs/${encodeURIComponent(id)}/meta`, {
        method: 'PUT',
        body: JSON.stringify({ title: clean }),
      })
      if (id === RD.selectedDocId) {
        RD.selectedDoc = { ...(RD.selectedDoc || {}), title: clean }
        if (RD.form) RD.form.title = clean
      }
      toast('文档已重命名', 'ok')
      await loadAll()
    } catch (err) {
      toast(err.message || '重命名文档失败', 'err')
    }
  }

  async function moveDoc(id, currentPath) {
    const current = normalizeCategoryPath(currentPath || '未分类')
    const paths = categoryPaths()
    if (!paths.includes(current)) paths.unshift(current)
    const target = await afPrompt({
      title: '移动到分类',
      message: '请选择目标分类：',
      label: '移动到分类',
      options: paths.map((p) => ({ value: p, label: p })),
      defaultValue: current,
      confirmText: '移动',
    })
    if (target === null || target === undefined) return
    const categoryPath = normalizeCategoryPath(target)
    if (categoryPath === current) return
    try {
      await api(`/api/requirement-docs/${encodeURIComponent(id)}/meta`, {
        method: 'PUT',
        body: JSON.stringify({ categoryPath }),
      })
      if (id === RD.selectedDocId) {
        RD.selectedDoc = { ...(RD.selectedDoc || {}), categoryPath }
        if (RD.form) RD.form.categoryPath = categoryPath
      }
      expandCategoryPath(categoryPath)
      toast(`文档已移动到「${categoryPath}」`, 'ok')
      await loadAll()
    } catch (err) {
      toast(err.message || '移动文档失败', 'err')
    }
  }

  function clearTreeDropMarker() {
    if (treeDropEl) treeDropEl.classList.remove('rd-drop-before', 'rd-drop-after', 'rd-drop-inside')
    treeDropEl = null
    treeDrop = null
  }
  function clearTreeDrag() {
    clearTreeDropMarker()
    if (treeDrag?.sourceEl) treeDrag.sourceEl.classList.remove('is-dragging')
    treeDrag = null
  }
  function handleTreeDragStart(event) {
    const folderEl = event.target.closest?.('[data-rd-folder]')
    const docEl = event.target.closest?.('[data-rd-doc]')
    if (!folderEl && !docEl) return
    if (treeClickTimer) { clearTimeout(treeClickTimer); treeClickTimer = null }
    if (folderEl) {
      const path = normalizeCategoryPath(folderEl.dataset.rdFolder)
      if (path === '未分类') { event.preventDefault(); return }
      treeDrag = { kind: 'folder', path, sourceEl: folderEl }
    } else {
      const id = docEl.dataset.rdDoc
      const doc = RD.docs.find((x) => x.id === id)
      if (!doc) return
      treeDrag = { kind: 'doc', id, sourceEl: docEl }
    }
    if (event.dataTransfer) {
      event.dataTransfer.effectAllowed = 'move'
      try { event.dataTransfer.setData('text/plain', treeDrag.kind === 'folder' ? treeDrag.path : treeDrag.id) } catch (_) {}
    }
    setTimeout(() => { treeDrag?.sourceEl?.classList.add('is-dragging') }, 0)
  }
  function handleTreeDragOver(event) {
    if (!treeDrag) return
    const tree = event.target.closest?.('[data-rd-tree]')
    if (!tree) return
    clearTreeDropMarker()
    const folderEl = event.target.closest('[data-rd-folder]')
    const docEl = event.target.closest('[data-rd-doc]')
    if (!folderEl && !docEl) {
      if (treeDrag.kind !== 'doc') return
      event.preventDefault()
      if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
      treeDrop = { kind: 'root' }
      return
    }
    const el = docEl || folderEl
    const rect = el.getBoundingClientRect()
    const ratio = (event.clientY - rect.top) / Math.max(1, rect.height)
    let placement = 'inside'
    if (docEl) placement = ratio < 0.5 ? 'before' : 'after'
    else if (treeDrag.kind === 'doc') placement = 'inside'
    else placement = ratio < 0.3 ? 'before' : ratio > 0.7 ? 'after' : 'inside'
    if (treeDrag.kind === 'folder' && folderEl) {
      const targetPath = normalizeCategoryPath(folderEl.dataset.rdFolder)
      if (targetPath === treeDrag.path) return
      if (targetPath.startsWith(treeDrag.path + '/')) return
      if (placement === 'inside' && targetPath === '未分类') return
    }
    if (docEl && treeDrag.kind === 'doc' && docEl.dataset.rdDoc === treeDrag.id) return
    event.preventDefault()
    if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
    el.classList.add(`rd-drop-${placement}`)
    treeDropEl = el
    treeDrop = { placement, folderPath: folderEl?.dataset.rdFolder || '', docId: docEl?.dataset.rdDoc || '' }
  }
  function handleTreeDragLeave(event) {
    if (!treeDrag) return
    const tree = event.target.closest?.('[data-rd-tree]')
    if (!tree) return
    if (event.relatedTarget && tree.contains(event.relatedTarget)) return
    clearTreeDropMarker()
  }
  async function dropFolderInTree(drag, drop) {
    const root = buildTree()
    const dragPath = normalizeCategoryPath(drag.path)
    let parentPath = ''
    let list = []
    let targetIndex = 0
    if (drop.placement === 'inside' && drop.folderPath) {
      const targetPath = normalizeCategoryPath(drop.folderPath)
      if (targetPath === dragPath || targetPath.startsWith(dragPath + '/')) throw new Error('不能移动到自身或子分类下')
      parentPath = targetPath
      const targetNode = findTreeNode(root, targetPath)
      list = (targetNode?.children || []).map((c) => c.path).filter((p) => p !== dragPath)
      targetIndex = list.length
    } else if (drop.folderPath) {
      const targetPath = normalizeCategoryPath(drop.folderPath)
      if (targetPath === dragPath || targetPath.startsWith(dragPath + '/')) throw new Error('不能移动到自身或子分类下')
      parentPath = categoryParent(targetPath)
      const parentNode = parentPath ? findTreeNode(root, parentPath) : root
      if (!parentNode) throw new Error('目标分类不存在')
      list = parentNode.children.map((c) => c.path).filter((p) => p !== dragPath)
      const targetIdx = list.indexOf(targetPath)
      if (targetIdx < 0) throw new Error('目标分类不存在')
      targetIndex = drop.placement === 'after' ? targetIdx + 1 : targetIdx
    } else {
      return
    }
    const newPath = parentPath ? `${parentPath}/${categoryLeafLocal(dragPath)}` : categoryLeafLocal(dragPath)
    if (newPath !== dragPath && list.includes(newPath)) throw new Error('目标分类已存在：' + newPath)
    list = list.filter((p) => p !== newPath)
    targetIndex = Math.max(0, Math.min(targetIndex, list.length))
    list.splice(targetIndex, 0, newPath)
    await api('/api/requirement-doc-categories/meta', {
      method: 'PUT',
      body: JSON.stringify({ projectId: RD.projectId, path: dragPath, parentPath, sortOrder: targetIndex + 1 }),
    })
    for (let i = 0; i < list.length; i++) {
      if (i === targetIndex) continue
      await api('/api/requirement-doc-categories/meta', {
        method: 'PUT',
        body: JSON.stringify({ projectId: RD.projectId, path: list[i], sortOrder: i + 1 }),
      })
    }
    remapCategoryState(dragPath, newPath)
    expandCategoryPath(newPath)
    toast(newPath === dragPath ? '分类排序已更新' : `分类已移动到「${newPath}」`, 'ok')
  }
  async function dropDocInTree(drag, drop) {
    const docId = drag.id
    const doc = RD.docs.find((d) => d.id === docId)
    if (!doc) throw new Error('需求文档不存在')
    const root = buildTree()
    let destCategory = ''
    let list = []
    let targetIndex = 0
    if (drop.placement === 'inside' && drop.folderPath) {
      destCategory = normalizeCategoryPath(drop.folderPath)
      const node = findTreeNode(root, destCategory)
      list = (node?.docs || []).map((d) => d.id).filter((id) => id !== docId)
      targetIndex = list.length
    } else if (drop.docId) {
      const targetDoc = RD.docs.find((d) => d.id === drop.docId)
      if (!targetDoc || targetDoc.id === docId) return
      destCategory = normalizeCategoryPath(targetDoc.categoryPath)
      const node = findTreeNode(root, destCategory)
      list = (node?.docs || []).map((d) => d.id).filter((id) => id !== docId)
      const idx = list.indexOf(targetDoc.id)
      if (idx < 0) throw new Error('目标文档不存在')
      targetIndex = drop.placement === 'after' ? idx + 1 : idx
    } else if (drop.kind === 'root') {
      destCategory = '未分类'
      const node = findTreeNode(root, destCategory)
      list = (node?.docs || []).map((d) => d.id).filter((id) => id !== docId)
      targetIndex = list.length
    } else {
      return
    }
    targetIndex = Math.max(0, Math.min(targetIndex, list.length))
    list.splice(targetIndex, 0, docId)
    await api(`/api/requirement-docs/${encodeURIComponent(docId)}/meta`, {
      method: 'PUT',
      body: JSON.stringify({ categoryPath: destCategory, sortOrder: targetIndex + 1 }),
    })
    for (let i = 0; i < list.length; i++) {
      if (list[i] === docId) continue
      await api(`/api/requirement-docs/${encodeURIComponent(list[i])}/meta`, {
        method: 'PUT',
        body: JSON.stringify({ sortOrder: i + 1 }),
      })
    }
    if (docId === RD.selectedDocId) {
      if (RD.selectedDoc) RD.selectedDoc = { ...RD.selectedDoc, categoryPath: destCategory }
      if (RD.form) RD.form.categoryPath = destCategory
    }
    expandCategoryPath(destCategory)
    toast(normalizeCategoryPath(doc.categoryPath) === destCategory ? '文档排序已更新' : `文档已移动到「${destCategory}」`, 'ok')
  }
  async function handleTreeDrop(event) {
    if (!treeDrag || !treeDrop) return
    if (!event.target.closest?.('[data-rd-tree]')) return
    event.preventDefault()
    event.stopPropagation()
    const drag = treeDrag
    const drop = treeDrop
    clearTreeDrag()
    try {
      if (drag.kind === 'folder') await dropFolderInTree(drag, drop)
      else await dropDocInTree(drag, drop)
    } catch (err) {
      toast(err.message || '移动失败', 'err')
    } finally {
      await loadAll()
    }
  }

  async function deleteDocById(id, title) {
    const label = String(title || '').trim()
    const message = `删除${label ? `「${label}」` : '该需求文档'}后，其历史版本将不可恢复；已派发的历史 Run 仍保留当时快照。确认删除？`
    const ok = await afConfirm({ title: '删除需求文档', message, confirmText: '删除', danger: true })
    if (!ok) return
    try {
      await api(`/api/requirement-docs/${encodeURIComponent(id)}`, { method: 'DELETE' })
      if (id === RD.selectedDocId) {
        RD.selectedDocId = ''
        RD.selectedDoc = null
        RD.form = null
      }
      toast('需求文档已删除', 'ok')
      await loadAll()
    } catch (err) {
      toast(err.message || '删除失败', 'err')
    }
  }

  function updateRequirementEditorTip() {
    const tip = root()?.querySelector('.rd-tool-tip')
    if (tip && RD.form) tip.textContent = `可拖拽 / 粘贴图片 · ${String(RD.form.content || '').length} 字`
  }

  function setRequirementTextareaValue(ta, value, selStart, selEnd) {
    ta.value = value
    RD.form.content = value
    RD.form.dirty = true
    ta.focus()
    if (selStart != null) ta.setSelectionRange(selStart, selEnd ?? selStart)
    updateRequirementEditorTip()
  }

  function applyMarkdownToolbar(action) {
    const ta = root()?.querySelector('[data-rd-field="content"]')
    if (!ta || !RD.form) return
    const value = ta.value
    const start = ta.selectionStart ?? value.length
    const end = ta.selectionEnd ?? start
    const selected = value.slice(start, end)
    const replaceSel = (text, selStart, selEnd) => {
      const next = value.slice(0, start) + text + value.slice(end)
      setRequirementTextareaValue(ta, next, selStart ?? start + text.length, selEnd ?? start + text.length)
    }
    const wrap = (left, right, placeholder) => {
      const inner = selected || placeholder || ''
      replaceSel(left + inner + right, start + left.length, start + left.length + inner.length)
    }
    const lineStart = value.lastIndexOf('\n', start - 1) + 1
    let lineEnd = value.indexOf('\n', end)
    if (lineEnd < 0) lineEnd = value.length
    const lineChunk = value.slice(lineStart, lineEnd) || selected || ''
    const prefixLines = (prefix) => {
      const lines = lineChunk.split('\n')
      const strip = /^(\d+\.\s+|[-*+]\s+|- \[[ xX]\]\s+|>\s+)/
      const text = lines.map((line, index) => `${prefix === '1. ' ? `${index + 1}. ` : prefix}${line.replace(strip, '')}`).join('\n')
      const next = value.slice(0, lineStart) + text + value.slice(lineEnd)
      setRequirementTextareaValue(ta, next, lineStart + text.length, lineStart + text.length)
    }
    switch (action) {
      case 'h1': prefixLines('# '); break
      case 'h2': prefixLines('## '); break
      case 'h3': prefixLines('### '); break
      case 'bold': wrap('**', '**', '加粗文本'); break
      case 'italic': wrap('*', '*', '斜体文本'); break
      case 'strike': wrap('~~', '~~', '删除线'); break
      case 'inline-code': wrap('`', '`', 'code'); break
      case 'ul': prefixLines('- '); break
      case 'ol': prefixLines('1. '); break
      case 'task': prefixLines('- [ ] '); break
      case 'quote': prefixLines('> '); break
      case 'code': {
        const inner = selected || '代码'
        replaceSel('```\n' + inner + '\n```', start + 4, start + 4 + inner.length)
        break
      }
      case 'link': {
        const label = selected || '链接文字'
        replaceSel(`[${label}](https://)`, start + 1, start + 1 + label.length)
        break
      }
      case 'table': replaceSel('\n| 列 1 | 列 2 |\n| --- | --- |\n| 内容 | 内容 |\n'); break
      case 'hr': replaceSel('\n---\n'); break
      default: break
    }
  }

  function insertRequirementMarkdown(markdown, { block = false } = {}) {
    if (!RD.form) return
    const ta = root()?.querySelector('[data-rd-field="content"]')
    if (!ta) {
      const separator = String(RD.form.content || '').trim() ? '\n\n' : ''
      RD.form.content = String(RD.form.content || '') + separator + markdown
      RD.form.dirty = true
      render()
      return
    }
    const value = ta.value
    const start = ta.selectionStart ?? value.length
    const end = ta.selectionEnd ?? start
    let insertion = markdown
    if (block) {
      if (start > 0 && value[start - 1] !== '\n') insertion = '\n' + insertion
      if (end < value.length && value[end] !== '\n') insertion = insertion + '\n'
    }
    const next = value.slice(0, start) + insertion + value.slice(end)
    const pos = start + insertion.length
    setRequirementTextareaValue(ta, next, pos, pos)
  }

  function requirementImageFiles(files) {
    return Array.from(files || []).filter((file) => file && (((file.type || '').startsWith('image/')) || /\.(png|jpe?g|webp|gif)$/i.test(file.name || '')))
  }

  async function uploadRequirementImages(files) {
    const accepted = requirementImageFiles(files)
    if (!accepted.length) return toast('请选择 PNG、JPEG、WebP、GIF 图片', 'info')
    const editor = toastEditor
    let uploaded = 0
    for (const file of accepted) {
      if (Number(file.size) > 10 * 1024 * 1024) {
        toast(`图片「${file.name || ''}」超过 10 MB，已跳过`, 'err')
        continue
      }
      try {
        const form = new FormData()
        form.append('file', file, file.name || 'image.png')
        if (RD.projectId) form.append('projectId', RD.projectId)
        if (RD.selectedDocId) form.append('docId', RD.selectedDocId)
        const res = await api('/api/requirement-doc-images', { method: 'POST', body: form })
        const alt = String(res?.name || 'image').replace(/]/g, '')
        if (editor && editor === toastEditor) {
          editor.exec('addImage', { imageUrl: res?.url || '', altText: alt })
        } else {
          const markdown = res?.markdown || `![${alt}](${res?.url || ''})`
          insertRequirementMarkdown(markdown, { block: true })
        }
        uploaded++
      } catch (err) {
        toast(err.message || '图片上传失败', 'err')
      }
    }
    if (uploaded && editor && editor === toastEditor && RD.form) {
      const markdown = editor.getMarkdown()
      if (RD.form.content !== markdown) {
        RD.form.content = markdown
        RD.form.dirty = true
      }
      updateRequirementEditorTip()
    }
    if (uploaded) toast(`已插入 ${uploaded} 张图片，保存或发布后生效`, 'ok')
  }

  async function handleClick(event) {
    const el = event.target.closest('[data-rd-refresh],[data-rd-tab],[data-rd-folder],[data-rd-new-doc],[data-rd-new-category],[data-rd-import-trigger],[data-rd-doc],[data-rd-save],[data-rd-publish],[data-rd-preview],[data-rd-versions],[data-rd-delete-doc],[data-rd-view-version],[data-rd-restore-version],[data-rd-new-iteration],[data-rd-iteration],[data-rd-save-iteration],[data-rd-delete-iteration],[data-rd-refresh-branches],[data-rd-dispatch],[data-rd-dispatch-doc],[data-rd-open-dispatch-doc],[data-rd-open-dispatch-iteration],[data-rd-dispatch-close],[data-rd-open-issues],[data-rd-md],[data-rd-image-trigger]')
    if (!el || !el.closest('#requirementsRoot')) return
    if (treeClickTimer && el.dataset.rdFolder === undefined && el.dataset.rdDoc === undefined) {
      clearTimeout(treeClickTimer)
      treeClickTimer = null
    }
    if (el.dataset.rdRefresh !== undefined) { await loadAll(); return }
    if (el.dataset.rdTab) { RD.tab = el.dataset.rdTab; RD.result = null; render(); return }
    if (el.dataset.rdFolder) {
      const path = el.dataset.rdFolder
      if (event.detail >= 2) {
        if (treeClickTimer) { clearTimeout(treeClickTimer); treeClickTimer = null }
        await renameCategory(path)
        return
      }
      if (event.detail === 0) {
        RD.collapsed[path] = !RD.collapsed[path]
        render()
        return
      }
      if (treeClickTimer) clearTimeout(treeClickTimer)
      treeClickTimer = setTimeout(() => {
        treeClickTimer = null
        RD.collapsed[path] = !RD.collapsed[path]
        render()
      }, 200)
      return
    }
    if (el.dataset.rdNewDoc !== undefined) { await startNewDocInFolder('未分类'); return }
    if (el.dataset.rdNewCategory !== undefined) { await createCategory(''); return }
    if (el.dataset.rdImportTrigger !== undefined) { root()?.querySelector('[data-rd-import]')?.click(); return }
    if (el.dataset.rdDoc) {
      const id = el.dataset.rdDoc
      if (event.detail >= 2) {
        if (treeClickTimer) { clearTimeout(treeClickTimer); treeClickTimer = null }
        await renameDoc(id, RD.docs.find((x) => x.id === id)?.title)
        return
      }
      if (event.detail === 0) { await selectDoc(id); return }
      if (treeClickTimer) clearTimeout(treeClickTimer)
      treeClickTimer = setTimeout(() => {
        treeClickTimer = null
        void selectDoc(id)
      }, 200)
      return
    }
    if (el.dataset.rdSave !== undefined) { await saveDoc(false); return }
    if (el.dataset.rdPublish !== undefined) { await saveDoc(true); return }
    if (el.dataset.rdPreview !== undefined) { RD.preview = !RD.preview; render(); return }
    if (el.dataset.rdMd) { applyMarkdownToolbar(el.dataset.rdMd); return }
    if (el.dataset.rdImageTrigger !== undefined) { root()?.querySelector('[data-rd-image-input]')?.click(); return }
    if (el.dataset.rdVersions !== undefined) { RD.showVersions = !RD.showVersions; render(); return }
    if (el.dataset.rdDeleteDoc !== undefined) {
      if (RD.selectedDocId) await deleteDocById(RD.selectedDocId, RD.form?.title || RD.selectedDoc?.title)
      return
    }
    if (el.dataset.rdViewVersion) {
      const v = RD.versions.find((x) => String(x.version) === String(el.dataset.rdViewVersion))
      if (v && RD.form) {
        if (!(await confirmDiscard(`载入 v${v.version} 会替换当前编辑器内容，未保存的修改将丢失。`))) return
        RD.form.content = v.content; RD.form.dirty = true; RD.preview = false; render(); toast(`已载入 v${v.version} 内容到编辑器，发布后会生成新版本`, 'info')
      }
      return
    }
    if (el.dataset.rdRestoreVersion) {
      const v = Number(el.dataset.rdRestoreVersion)
      if (!(await afConfirm({ title: '回滚为新版本', message: `确定把当前需求文档回滚到 v${v} 吗？会基于 v${v} 生成一个新的已发布版本，不覆盖历史版本；当前未保存草稿会被替换。`, confirmText: '回滚为新版本', danger: true }))) return
      try {
        RD.busy = true; render()
        const res = await api(`/api/requirement-docs/${encodeURIComponent(RD.selectedDocId)}/restore`, { method: 'POST', body: JSON.stringify({ version: v }) })
        RD.selectedDoc = res.document
        RD.form = { title: res.document.title, categoryPath: res.document.categoryPath, content: res.document.content, changeNote: '', dirty: false }
        toast(`已回滚为 v${res.version.version}（生成新版本，不覆盖历史）`, 'ok')
        await loadAll()
      } catch (err) { toast(err.message || '回滚失败', 'err') } finally { RD.busy = false; render() }
      return
    }
    if (el.dataset.rdNewIteration !== undefined) { RD.tab = 'iterations'; await selectIteration(''); return }
    if (el.dataset.rdIteration) { await selectIteration(el.dataset.rdIteration); return }
    if (el.dataset.rdSaveIteration !== undefined) { await saveIteration(); return }
    if (el.dataset.rdDeleteIteration !== undefined) {
      if (!RD.iterationForm?.id) return
      const ok = await afConfirm({ title: '删除本期需求', message: '确认删除本期需求？引用关系会一并删除，但需求文档不受影响。', confirmText: '删除', danger: true })
      if (!ok) return
      try { await api(`/api/requirement-iterations/${encodeURIComponent(RD.iterationForm.id)}`, { method: 'DELETE' }); toast('本期需求已删除', 'ok'); RD.selectedIterationId = ''; RD.iterationForm = null; await loadAll() } catch (err) { toast(err.message || '删除失败', 'err') }
      return
    }
    if (el.dataset.rdRefreshBranches !== undefined) { RD.branchesRepo = ''; await fetchBranches(); return }
    if (el.dataset.rdOpenDispatchDoc !== undefined || el.dataset.rdOpenDispatchIteration !== undefined) { openDispatchModal(el); return }
    if (el.dataset.rdDispatchClose !== undefined) { closeDispatchModal(); return }
    if (el.dataset.rdDispatch !== undefined) { await dispatchIteration(); return }
    if (el.dataset.rdDispatchDoc !== undefined) { await dispatchDoc(); return }
    if (el.dataset.rdOpenIssues !== undefined) { closeDispatchModal(); if (typeof switchView === 'function') switchView('issues'); return }
  }

  function handleInput(event) {
    const el = event.target.closest('[data-rd-field],[data-rd-iter-field],[data-rd-search],[data-rd-branch-input],[data-rd-edit-scope],[data-rd-reference-paths]')
    if (!el || !el.closest('#requirementsRoot')) return
    if (el.dataset.rdReferencePaths !== undefined) { RD.referencePaths = el.value; return }
    if (el.dataset.rdField) {
      if (RD.form) {
        RD.form[el.dataset.rdField] = el.value
        RD.form.dirty = true
        if (el.dataset.rdField === 'content') updateRequirementEditorTip()
      }
      return
    }
    if (el.dataset.rdIterField) { if (RD.iterationForm) RD.iterationForm[el.dataset.rdIterField] = el.value; return }
    if (el.dataset.rdSearch !== undefined) { RD.search = el.value; updateDocsTree(); return }
    if (el.dataset.rdBranchInput !== undefined) { RD.branch = el.value; return }
    if (el.dataset.rdEditScope !== undefined) { RD.editScope = el.value; return }
  }

  function handleChange(event) {
    const el = event.target.closest('[data-rd-iter-doc],[data-rd-iter-version],[data-rd-repo],[data-rd-branch],[data-rd-dispatch-now],[data-rd-import],[data-rd-image-input]')
    if (!el || !el.closest('#requirementsRoot')) return
    if (el.dataset.rdImageInput !== undefined) {
      const files = Array.from(el.files || [])
      el.value = ''
      if (files.length) void uploadRequirementImages(files)
      return
    }
    if (el.dataset.rdIterDoc) {
      const docId = el.dataset.rdIterDoc
      const doc = RD.docs.find((x) => x.id === docId)
      if (!RD.iterationForm) return
      const items = Array.isArray(RD.iterationForm.items) ? RD.iterationForm.items.slice() : []
      const idx = items.findIndex((x) => x.docId === docId)
      if (el.checked && doc) {
        if (idx < 0) items.push({ docId, version: doc.version, docTitle: doc.title, categoryPath: doc.categoryPath })
      } else if (idx >= 0) {
        items.splice(idx, 1)
      }
      RD.iterationForm.items = items
      render()
      return
    }
    if (el.dataset.rdIterVersion) {
      const docId = el.dataset.rdIterVersion
      const version = Number(el.value) || 0
      if (!RD.iterationForm) return
      const item = (RD.iterationForm.items || []).find((x) => x.docId === docId)
      if (item) item.version = version
      render()
      return
    }
    if (el.dataset.rdRepo !== undefined) {
      RD.repoId = el.value
      RD.branch = ''
      RD.branches = []
      RD.branchesRepo = ''
      RD.branchesError = ''
      void fetchBranches()
      return
    }
    if (el.dataset.rdBranch !== undefined) {
      RD.branch = el.value
      const input = root()?.querySelector('[data-rd-branch-input]')
      if (input && input.value !== RD.branch) input.value = RD.branch
      return
    }
    if (el.dataset.rdDispatchNow !== undefined) { RD.dispatchNow = el.checked; return }
    if (el.dataset.rdImport !== undefined) {
      const file = el.files && el.files[0]
      if (!file) return
      const reader = new FileReader()
      reader.onload = async () => {
        if (!(await confirmDiscard('导入 Markdown 会替换当前编辑器内容，未保存的修改将丢失。'))) return
        RD.tab = 'documents'
        RD.selectedDocId = ''
        RD.selectedDoc = null
        RD.versions = []
        RD.showVersions = false
        RD.preview = false
        RD.result = null
        RD.dispatchOpen = false
        RD.form = { title: file.name.replace(/\.(md|markdown|txt)$/i, ''), categoryPath: '未分类', content: String(reader.result || ''), changeNote: '', dirty: false }
        render()
        toast('已导入 Markdown，确认分类后保存', 'ok')
      }
      reader.readAsText(file)
      el.value = ''
    }
  }

  function bind() {
    if (bound) return
    const host = document.getElementById('requirementsRoot')
    if (!host) return
    bound = true
    host.addEventListener('click', (e) => { void handleClick(e) })
    host.addEventListener('input', handleInput)
    host.addEventListener('change', handleChange)
    host.addEventListener('contextmenu', handleRequirementContextMenu)
    host.addEventListener('dragstart', handleTreeDragStart)
    host.addEventListener('dragover', handleTreeDragOver)
    host.addEventListener('dragleave', handleTreeDragLeave)
    host.addEventListener('drop', handleTreeDrop)
    host.addEventListener('dragend', clearTreeDrag)
    const dropZone = (target) => target?.closest?.('.rd-toast-editor-shell') || target?.closest?.('[data-rd-field="content"]') || null
    host.addEventListener('paste', (e) => {
      if (!dropZone(e.target)) return
      const items = Array.from(e.clipboardData?.items || [])
      const files = items.filter((item) => item.kind === 'file' && String(item.type || '').startsWith('image/')).map((item) => item.getAsFile()).filter(Boolean)
      if (!files.length) return
      e.preventDefault()
      e.stopPropagation()
      void uploadRequirementImages(files)
    }, true)
    host.addEventListener('dragover', (e) => {
      const wrap = dropZone(e.target)
      const hasFiles = Array.from(e.dataTransfer?.items || []).some((item) => item.kind === 'file')
      if (!wrap || !hasFiles) return
      e.preventDefault()
      wrap.classList.add('is-drop')
      if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
    }, true)
    host.addEventListener('dragleave', (e) => {
      const wrap = dropZone(e.target)
      if (wrap && !wrap.contains(e.relatedTarget)) wrap.classList.remove('is-drop')
    }, true)
    host.addEventListener('drop', (e) => {
      const wrap = dropZone(e.target)
      if (!wrap) return
      const files = Array.from(e.dataTransfer?.files || [])
      const images = requirementImageFiles(files)
      if (!images.length) return
      e.preventDefault()
      e.stopPropagation()
      wrap.classList.remove('is-drop')
      void uploadRequirementImages(images)
    }, true)
    host.addEventListener('toggle', (e) => {
      const details = e.target.closest?.('[data-rd-dispatch-details]')
      if (details) RD.dispatchOpen = details.open
    }, true)
    host.addEventListener('keydown', (e) => {
      const row = e.target.closest?.('.rd-folder-row')
      if (row && (e.key === 'Enter' || e.key === ' ')) {
        e.preventDefault()
        row.click()
      }
    })
    document.addEventListener('pointerdown', (e) => {
      if (!(e.target instanceof Element) || !e.target.closest('#rdContextMenu')) closeContextMenu()
    })
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        if (RD.dispatchOpen) { closeDispatchModal(); return }
        closeContextMenu()
      }
    })
    window.addEventListener('resize', closeContextMenu)
  }

  window.loadRequirementsView = async function loadRequirementsView() {
    bind()
    await ensureCatalog()
    if (hasState() && state.projectFilter) RD.projectId = state.projectFilter
    if (!RD.projectId) RD.projectId = projects()[0]?.id || ''
    if (!RD.loaded && !RD.loading) await loadAll()
    else render()
  }

  window.refreshRequirementsProject = function refreshRequirementsProject() {
    if (hasState() && state.projectFilter && state.projectFilter !== RD.projectId) {
      RD.projectId = state.projectFilter
      RD.selectedDocId = ''
      RD.selectedDoc = null
      RD.form = null
      RD.selectedIterationId = ''
      RD.iterationForm = null
      RD.repoId = ''
      RD.branch = ''
      RD.branches = []
      RD.branchesRepo = ''
      RD.branchesError = ''
      void loadAll()
    }
  }
})();
