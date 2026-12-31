// 禅道 Bug 列表与任务分配（原生 LoopForge 页面模块）
// 依赖 app.js 中的 api / toast / escapeHTML / state / lfT；issues.js 中的仓库 URL 解析。
(function () {
  const ZT = {
    loaded: false,
    loading: false,
    settings: null,
    products: [],
    productId: '',
    bugs: [],
    bugsError: '',
    productsError: '',
    selected: new Set(),
    statusFilter: 'all',
    search: '',
    onlyMine: true,
    settingsOpen: false,
    settingsBusy: false,
    testResult: null,
    projectId: '',
    repositoryId: '',
    workflowId: '',
    strategy: 'shared_branch',
    targetBranch: '',
    editScope: '',
    mergePolicy: 'mr_only',
    automation: null,
    automationEnabled: false,
    automationIntervalMinutes: 5,
    automationStatus: 'active',
    automationMaxPerRun: 3,
    automationBusy: false,
    automationRunning: false,
    automationError: '',
    branches: [],
    branchesForRepo: '',
    branchesLoaded: false,
    branchesLoading: false,
    branchesError: '',
    branchAuthHost: '',
    branchAuthToken: '',
    branchAuthBusy: false,
    dispatchNow: true,
    assignBusy: false,
    cliCatalog: null,
    cliExecutors: [],
    cliId: '',
    cliBusy: false,
    cliError: '',
    cliLoading: false,
    result: null,
    resultPollTimer: null,
    resultPollBusy: false,
    users: [],
    usersLoaded: false,
    usersLoading: false,
    usersError: '',
    drawer: null,
    importOpen: false,
    importMode: 'create',
    importEditRepoId: '',
    importBusy: false,
    importError: '',
    importForm: { projectId: '', repoUrl: '', token: '', defaultBranch: 'main', makeDefault: true },
  }
  let ztEscapeBound = false
  let branchRequestSeq = 0

  const SEVERITY = { '1': '致命', '2': '严重', '3': '一般', '4': '建议' }
  const PRIORITY = { '1': '紧急', '2': '高', '3': '中', '4': '低' }
  const BUG_STATUS = {
    active: '激活', resolved: '已修改（已解决）', closed: '已关闭', postponed: '延期',
    feedback: '反馈', duplicate: '重复', 'not-a-bug': '非 Bug',
  }
  const RESOLUTION = {
    bydesign: '设计如此', duplicate: '重复 Bug', external: '外部原因', fixed: '已解决',
    notrepro: '无法重现', postponed: '延期处理', willnotfix: '不予解决', tostory: '转需求',
  }
  const BUG_TYPE = {
    codeerror: '代码错误', config: '配置相关', install: '安装部署', security: '安全相关',
    performance: '性能问题', standard: '标准规范', automation: '测试脚本',
    designdefect: '设计缺陷', others: '其他',
  }
  const ACTION_LABELS = {
    opened: '创建', edited: '编辑', commented: '评论', assigned: '指派', resolved: '解决',
    closed: '关闭', activated: '激活', bugconfirmed: '确认', confirmed: '确认',
    deleted: '删除', restored: '还原', linked: '关联',
  }
  const BUG_ACTION_META = {
    comment: { label: '评论', endpoint: 'comment', title: '确认添加评论', danger: false },
    assign: { label: '指派', endpoint: 'assign', title: '确认指派 Bug', danger: false },
    resolve: { label: '解决', endpoint: 'resolve', title: '确认解决 Bug', danger: false },
    close: { label: '关闭', endpoint: 'close', title: '确认关闭 Bug', danger: true },
    confirm: { label: '确认', endpoint: 'confirm', title: '确认 Bug', danger: false },
    active: { label: '激活', endpoint: 'active', title: '确认激活 Bug', danger: true },
  }

  function root() { return document.getElementById('zentaoRoot') }
  function severityLabel(v) { return SEVERITY[v] ? `${SEVERITY[v]}（${v}）` : (v || '—') }
  function priorityLabel(v) { return PRIORITY[v] ? `${PRIORITY[v]}（${v}）` : (v || '—') }
  function statusLabel(v) { return BUG_STATUS[v] || v || '—' }
  function resolutionLabel(v) { return RESOLUTION[v] || v || '—' }
  function bugTypeLabel(v) { return BUG_TYPE[v] || v || '—' }
  function actionLabel(v) { const key = String(v || '').toLowerCase(); return ACTION_LABELS[key] || v || '操作' }
  function formatFileSize(value) {
    const bytes = Number(value)
    if (!Number.isFinite(bytes) || bytes <= 0) return ''
    if (bytes < 1024) return `${bytes} B`
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
  }
  function hasState() { return typeof state !== 'undefined' && !!state.data }
  function projects() { return (hasState() && state.data.projects) || [] }
  function repositories() { return (hasState() && state.data.repositories) || [] }
  function workflows() { return (hasState() && state.data.workflows) || [] }
  function currentUser() { return typeof state !== 'undefined' ? state.currentUser : null }

  function projectRepos(projectId) {
    return repositories().filter((repo) => repo.projectId === projectId)
  }

  function workflowOptionLabel(w) {
    if (w.id === 'issue-fix-quick') return '极简 Bug 修复 LOOP（直接改代码）'
    if (w.id === 'issue-fix-production') return '通用缺陷修复 LOOP（issue-fix-production）'
    return w.name || w.id
  }

  function projectWorkflows(projectId) {
    const list = workflows().filter((wf) => wf.status !== 'archived' && (!wf.projectId || wf.projectId === projectId))
    const preferred = list.find((wf) => wf.id === 'issue-fix-quick') || list.find((wf) => wf.id === 'issue-fix-production')
    const projectOwn = list.filter((wf) => wf.projectId === projectId && wf.id !== preferred?.id)
    const generic = list.filter((wf) => !wf.projectId && wf.id !== preferred?.id)
    return [preferred, ...projectOwn, ...generic].filter(Boolean)
  }

  function ensureCatalog() {
    if (typeof state === 'undefined') return Promise.resolve()
    state.data = state.data || {}
    const jobs = []
    if (!Array.isArray(state.data.projects)) jobs.push(api('/api/projects', { silent: true }).then((rows) => { state.data.projects = rows || [] }))
    if (!Array.isArray(state.data.repositories)) jobs.push(api('/api/repositories', { silent: true }).then((rows) => { state.data.repositories = rows || [] }))
    if (!Array.isArray(state.data.workflows)) jobs.push(api('/api/workflows', { silent: true }).then((rows) => { state.data.workflows = rows || [] }))
    return Promise.all(jobs).catch(() => {})
  }

  function isProtectedBranch(name, repo) {
    const branch = String(name || '').trim().toLowerCase()
    if (!branch) return true
    if (['master', 'main', 'prod', 'production'].includes(branch)) return true
    const def = String(repo?.defaultBranch || '').trim().toLowerCase()
    return Boolean(def) && branch === def
  }

  function parseEditScope(text) {
    return String(text || '').split(/[\n\r,]+/).map((item) => item.trim().replace(/\\/g, '/').replace(/^\.\//, '').replace(/\/+$/, '')).filter(Boolean)
  }

  function requiresMergeApproval(name, repo) {
    const branch = String(name || '').trim().toLowerCase()
    if (!branch) return true
    if (isProtectedBranch(branch, repo)) return true
    return ['test', 'dev', 'develop', 'development', 'qa', 'uat', 'staging', 'pre'].includes(branch)
  }

  function normalizeMergePolicy(value) {
    return String(value || '').trim().toLowerCase() === 'auto_merge_target' ? 'auto_merge_target' : 'mr_only'
  }

  function applyAutomationConfig(cfg) {
    if (!cfg || typeof cfg !== 'object') return
    ZT.automation = cfg
    ZT.automationEnabled = Boolean(cfg.enabled)
    ZT.automationIntervalMinutes = Number(cfg.intervalMinutes) > 0 ? Number(cfg.intervalMinutes) : 5
    ZT.automationStatus = String(cfg.statusFilter || 'active')
    ZT.automationMaxPerRun = Number(cfg.maxPerRun) > 0 ? Number(cfg.maxPerRun) : 3
    if (cfg.onlyMine !== undefined) ZT.onlyMine = Boolean(cfg.onlyMine)
    if (String(cfg.productId || '').trim() && ZT.products.some((p) => String(p.id) === String(cfg.productId))) ZT.productId = String(cfg.productId)
    if (String(cfg.projectId || '').trim() && projects().some((p) => p.id === cfg.projectId)) ZT.projectId = cfg.projectId
    if (String(cfg.repositoryId || '').trim() && projectRepos(ZT.projectId).some((r) => r.id === cfg.repositoryId)) ZT.repositoryId = cfg.repositoryId
    if (String(cfg.workflowId || '').trim() && projectWorkflows(ZT.projectId).some((w) => w.id === cfg.workflowId)) ZT.workflowId = cfg.workflowId
    if (cfg.strategy === 'shared_branch' || cfg.strategy === 'per_bug_branch') ZT.strategy = cfg.strategy
    if (String(cfg.targetBranch || '').trim()) ZT.targetBranch = String(cfg.targetBranch).trim()
    ZT.editScope = Array.isArray(cfg.editScope) ? cfg.editScope.join('\n') : String(cfg.editScope || '')
    ZT.mergePolicy = normalizeMergePolicy(cfg.mergePolicy)
    const automationRepo = repositories().find((r) => r.id === ZT.repositoryId)
    if (requiresMergeApproval(ZT.targetBranch, automationRepo)) ZT.mergePolicy = 'mr_only'
  }

  async function fetchAutomation() {
    try {
      const cfg = await api('/api/zentao/automation', { silent: true })
      applyAutomationConfig(cfg)
      ZT.automationError = ''
    } catch (err) {
      ZT.automationError = err.message || '读取定时派活配置失败'
    }
  }

  function automationPayload() {
    const repo = repositories().find((r) => r.id === ZT.repositoryId)
    return {
      enabled: ZT.automationEnabled,
      intervalMinutes: Number(ZT.automationIntervalMinutes) || 5,
      productId: ZT.productId,
      projectId: ZT.projectId,
      repositoryId: ZT.repositoryId,
      workflowId: ZT.workflowId,
      strategy: ZT.strategy,
      targetBranch: ZT.targetBranch.trim(),
      editScope: parseEditScope(ZT.editScope),
      mergePolicy: (ZT.strategy === 'shared_branch' || requiresMergeApproval(ZT.targetBranch, repo)) ? 'mr_only' : normalizeMergePolicy(ZT.mergePolicy),
      onlyMine: ZT.onlyMine,
      statusFilter: ZT.automationStatus || 'active',
      maxPerRun: Number(ZT.automationMaxPerRun) || 3,
      ownerUserId: Number(ZT.automation?.ownerUserId || currentUser()?.id || 0),
    }
  }

  async function saveAutomationConfig() {
    if (ZT.automationBusy) return
    const payload = automationPayload()
    if (!payload.productId) { toast('请先选择禅道产品', 'info'); return }
    if (!payload.projectId) { toast('请选择 LoopForge 项目', 'info'); return }
    if (!payload.repositoryId) { toast('请选择目标代码仓库', 'info'); return }
    if (!payload.workflowId) { toast('请选择 Bug 修复 LOOP', 'info'); return }
    if (!payload.targetBranch) { toast('请先配置修改目标分支', 'info'); return }
    const repo = repositories().find((r) => r.id === payload.repositoryId)
    if (isProtectedBranch(payload.targetBranch, repo)) {
      toast(`${payload.targetBranch} 是生产分支（master/main/仓库默认分支），不能用于自动修改或自动合并`, 'err')
      return
    }
    ZT.automationBusy = true
    ZT.automationError = ''
    ztRender()
    try {
      ZT.automation = await api('/api/zentao/automation', { method: 'PUT', body: JSON.stringify(payload) })
      toast(ZT.automationEnabled ? '定时派活配置已保存' : '派活配置已保存（定时派活未启用）', 'ok')
    } catch (err) {
      ZT.automationError = err.message || '保存定时派活配置失败'
      toast(ZT.automationError, 'err')
    } finally {
      ZT.automationBusy = false
      ztRender()
    }
  }

  async function runAutomationNow() {
    if (ZT.automationRunning) return
    if (!ZT.automation?.projectId) { toast('请先保存定时派活配置', 'info'); return }
    ZT.automationRunning = true
    ZT.automationError = ''
    ztRender()
    try {
      const data = await api('/api/zentao/automation/run', { method: 'POST', body: '{}' })
      if (data?.automation) ZT.automation = data.automation
      const msg = data?.automation?.lastRunMessage || '已运行一次'
      toast(msg, data?.automation?.lastRunStatus === 'failed' ? 'err' : 'ok')
      await fetchBugs()
      ztRender()
    } catch (err) {
      ZT.automationError = err.message || '立即运行失败'
      toast(ZT.automationError, 'err')
      if (err?.automation) ZT.automation = err.automation
    } finally {
      ZT.automationRunning = false
      ztRender()
    }
  }

  function pickDefaults() {
    const pList = projects()
    if (!ZT.projectId || !pList.some((p) => p.id === ZT.projectId)) {
      ZT.projectId = (typeof state !== 'undefined' && state.projectFilter) || pList[0]?.id || ''
    }
    if (!ZT.projectId) return
    const repoList = projectRepos(ZT.projectId)
    const project = pList.find((p) => p.id === ZT.projectId)
    if (!ZT.repositoryId || !repoList.some((r) => r.id === ZT.repositoryId)) {
      const preferredRepo = repoList.find((r) => r.id === project?.defaultRepositoryId) || repoList[0]
      ZT.repositoryId = preferredRepo?.id || ''
    }
    const wfList = projectWorkflows(ZT.projectId)
    if (!ZT.workflowId || !wfList.some((w) => w.id === ZT.workflowId)) {
      ZT.workflowId = wfList.find((w) => w.id === 'issue-fix-quick')?.id || wfList.find((w) => w.id === 'issue-fix-production')?.id || wfList[0]?.id || ''
    }
  }

  async function fetchSettings() {
    try {
      ZT.settings = await api('/api/zentao/settings', { silent: true })
      if (!ZT.settings?.configured) ZT.settingsOpen = true
    } catch (err) {
      ZT.settings = null
      toast(err.message || '读取禅道设置失败', 'err')
    }
  }

  async function fetchUsers(force) {
    if (!ZT.settings?.configured) return
    if (ZT.usersLoading) return
    if (ZT.usersLoaded && !force) return
    ZT.usersLoading = true
    ZT.usersError = ''
    try {
      const rows = await api('/api/zentao/users', { silent: true })
      ZT.users = Array.isArray(rows) ? rows : []
      ZT.usersLoaded = true
    } catch (err) {
      ZT.usersError = err.message || '读取禅道用户列表失败'
    } finally {
      ZT.usersLoading = false
      if (ZT.drawer) renderDrawer()
    }
  }

  async function fetchProducts() {
    ZT.productsError = ''
    if (!ZT.settings?.configured) {
      ZT.products = []
      ZT.productId = ''
      return
    }
    try {
      const rows = await api('/api/zentao/products', { silent: true })
      ZT.products = Array.isArray(rows) ? rows : []
      const saved = String(ZT.settings.productId || '')
      if (!ZT.productId || !ZT.products.some((p) => String(p.id) === ZT.productId)) {
        ZT.productId = ZT.products.some((p) => String(p.id) === saved)
          ? saved
          : (ZT.products[0] ? String(ZT.products[0].id) : '')
      }
    } catch (err) {
      ZT.products = []
      ZT.productsError = err.message || '读取禅道产品失败'
    }
  }

  async function fetchBugs() {
    ZT.bugsError = ''
    if (!ZT.settings?.configured || !ZT.productId) {
      ZT.bugs = []
      ZT.selected.clear()
      return
    }
    try {
      const params = new URLSearchParams({ productId: ZT.productId, page: '1', limit: '200' })
      if (ZT.statusFilter !== 'all') params.set('status', ZT.statusFilter)
      const data = await api('/api/zentao/bugs?' + params.toString(), { silent: true })
      ZT.bugs = Array.isArray(data?.items) ? data.items : []
      const live = new Set(ZT.bugs.map((b) => String(b.id)))
      ZT.selected = new Set([...ZT.selected].filter((id) => live.has(id)))
    } catch (err) {
      ZT.bugs = []
      ZT.bugsError = err.message || '读取禅道 Bug 列表失败'
    }
  }

  function clearBranches() {
    branchRequestSeq += 1
    ZT.branches = []
    ZT.branchesForRepo = ''
    ZT.branchesLoaded = false
    ZT.branchesLoading = false
    ZT.branchesError = ''
    ZT.branchAuthHost = ''
    ZT.branchAuthToken = ''
    ZT.branchAuthBusy = false
  }

  async function fetchBranches(force) {
    const repoId = ZT.repositoryId
    if (!repoId) {
      clearBranches()
      return
    }
    if (!force && ZT.branchesForRepo === repoId && ZT.branchesLoaded) return
    if (ZT.branchesForRepo !== repoId) {
      ZT.branches = []
      ZT.branchesLoaded = false
      ZT.branchesError = ''
    }
    const seq = ++branchRequestSeq
    ZT.branchesForRepo = repoId
    ZT.branchesLoading = true
    ZT.branchesError = ''
    ZT.branchAuthHost = ''
    refreshBranchArea()
    try {
      const data = await api(`/api/repositories/${encodeURIComponent(repoId)}/branches`, { silent: true })
      if (seq !== branchRequestSeq || ZT.repositoryId !== repoId) return
      const raw = Array.isArray(data?.branches) ? data.branches : []
      const list = [...new Set(raw
        .map((item) => (typeof item === 'string' ? item.trim() : String(item?.name || '').trim()))
        .filter(Boolean))]
      ZT.branches = list
      ZT.branchesLoaded = true
      const repo = repositories().find((item) => item.id === repoId)
      if (ZT.targetBranch && (!list.includes(ZT.targetBranch) || isProtectedBranch(ZT.targetBranch, repo))) ZT.targetBranch = ''
      if (ZT.targetBranch && ZT.mergePolicy === 'auto_merge_target' && requiresMergeApproval(ZT.targetBranch, repo)) ZT.mergePolicy = 'mr_only'
    } catch (err) {
      if (seq !== branchRequestSeq || ZT.repositoryId !== repoId) return
      ZT.branches = []
      ZT.branchesLoaded = true
      ZT.branchesError = err.message || '读取远程分支失败'
      const repo = repositories().find((item) => item.id === repoId)
      const host = String(err.host || pickGitLabHost(repo?.webUrl || repo?.cloneUrl || '') || '').trim().toLowerCase()
      const message = String(ZT.branchesError)
      const needsAuth = Boolean(host) && (
        err.code === 'git_credentials_required' ||
        /could not read Username|terminal prompts disabled|Authentication failed|访问令牌|permission denied|access denied/i.test(message)
      )
      ZT.branchAuthHost = needsAuth ? host : ''
    } finally {
      if (seq === branchRequestSeq && ZT.repositoryId === repoId) {
        ZT.branchesLoading = false
        refreshBranchArea()
      }
    }
  }

  async function saveBranchToken() {
    if (ZT.branchAuthBusy) return
    const host = String(ZT.branchAuthHost || '').trim()
    const token = String(ZT.branchAuthToken || '').trim()
    if (!host) return
    if (!token) { toast('请填写 Git 访问令牌', 'info'); return }
    const user = currentUser()
    if (!user?.id) { toast('当前未登录用户，无法保存 Git 访问令牌', 'err'); return }
    ZT.branchAuthBusy = true
    ZT.branchesError = ''
    ztRender()
    try {
      const creds = await api(`/api/users/${encodeURIComponent(user.id)}/git-http-credentials`, {
        method: 'PUT',
        body: JSON.stringify({
          host,
          name: `${host} GitLab`,
          platform: 'gitlab',
          username: 'oauth2',
          token,
        }),
      })
      if (user) user.gitHttpCredentialsConfigured = Array.isArray(creds) ? creds.length > 0 : true
      ZT.branchAuthBusy = false
      ZT.branchAuthToken = ''
      ZT.branchAuthHost = ''
      toast('Git 访问令牌已保存，正在重新读取远程分支', 'ok')
      await fetchBranches(true)
    } catch (err) {
      ZT.branchAuthBusy = false
      ZT.branchesError = err.message || '保存 Git 访问令牌失败'
      ztRender()
    }
  }

  function mineAccount() { return String(ZT.settings?.account || '').trim().toLowerCase() }
  function isMine(bug) {
    const account = mineAccount()
    if (!account) return true
    return String(bug.assignedTo || '').trim().toLowerCase() === account
  }

  function filteredBugs() {
    let list = ZT.bugs
    if (ZT.onlyMine && mineAccount()) list = list.filter(isMine)
    const keyword = String(ZT.search || '').trim().toLowerCase()
    if (!keyword) return list
    return list.filter((bug) =>
      String(bug.id || '').toLowerCase().includes(keyword) ||
      String(bug.title || '').toLowerCase().includes(keyword) ||
      String(bug.description || '').toLowerCase().includes(keyword) ||
      String(bug.aiDescription || '').toLowerCase().includes(keyword),
    )
  }

  function bugDescription(bug, branch, strategy, mergePolicy) {
    const mergeMode = normalizeMergePolicy(mergePolicy)
    const repo = repositories().find((r) => r.id === ZT.repositoryId)
    const approvalBranch = requiresMergeApproval(branch, repo)
    const branchText = strategy === 'shared_branch'
      ? `修改分支：${branch}（人工验收通过后在该分支提交推送；MR 指向仓库默认主分支，合并需人工确认）`
      : `目标分支：${branch}（每个 Bug 从该分支创建独立修复分支；人工验收通过后推送并创建 MR）`
    const mergeText = strategy === 'shared_branch'
      ? '合并策略：严禁自动合并；人工验收通过后才提交推送与创建 MR，合并到目标分支必须由人工确认'
      : (mergeMode === 'auto_merge_target' && !approvalBranch
        ? '合并策略：修复完成后自动合并到目标分支（test/dev/master/main 及仓库默认等需审批分支永不自动合并）'
        : '合并策略：仅创建 MR，不自动合并，等待人工确认（test/dev/master/main 等分支必须人工审批后才可合并）')
    const aiNote = String(bug.aiDescription || '').trim()
    const lines = [
      `禅道 Bug #${bug.id}：${bug.title}`,
      `严重程度：${bug.severity || '-'} · 优先级：${bug.priority || '-'} · 状态：${bug.status || '-'}`,
      branchText,
      mergeText,
      '流程要求：根据 AI 修复描述和 Bug 描述定位并最小修复，先提交人工验收；人工验收通过后才能提交推送分支、创建 MR；严禁自动合并到 test/dev/master/main 或仓库默认分支。',
    ]
    const scope = parseEditScope(ZT.editScope)
    if (scope.length) lines.push(`允许修改范围（只能改这些文件/目录，范围外修改会被拦截）：${scope.join('、')}`)
    if (bug.url) lines.push(`禅道链接：${bug.url}`)
    if (aiNote) {
      lines.push('', 'AI 修复描述（给 AI 改代码用，优先级最高；与下方禅道原始描述冲突时以此为准）：', aiNote)
      lines.push('', 'Bug 原始描述 / 重现步骤（仅作背景参考，不要偏离 AI 修复描述）：', bug.description || '（无详细描述）')
    } else {
      lines.push('', 'Bug 描述 / 重现步骤：', bug.description || '（无详细描述）')
    }
    lines.push('', '定位要求：先检索并确认根因对应的具体文件路径、符号和行号，在 design.md 写出「受影响文件」清单后再修改；只改最小必要文件，补充必要验证并说明修改内容与结果。')
    return lines.join('\n')
  }

  async function saveSettings() {
    const box = root()
    const body = {
      baseUrl: box.querySelector('[data-zt-setting-url]')?.value.trim() || '',
      account: box.querySelector('[data-zt-setting-account]')?.value.trim() || '',
      password: box.querySelector('[data-zt-setting-password]')?.value || '',
      productId: box.querySelector('[data-zt-setting-product]')?.value.trim() || '',
    }
    ZT.settingsBusy = true
    ztRender()
    try {
      ZT.settings = await api('/api/zentao/settings', { method: 'PUT', body: JSON.stringify(body) })
      toast('禅道配置已保存', 'ok')
      ZT.settingsOpen = false
      ZT.testResult = null
      ZT.products = []
      ZT.productId = ''
      ZT.selected.clear()
      ZT.users = []
      ZT.usersLoaded = false
      ZT.usersError = ''
      await fetchProducts()
      if (ZT.settings?.configured) await fetchUsers(true)
      await fetchBugs()
    } catch (err) {
      toast(err.message || '保存禅道配置失败', 'err')
    } finally {
      ZT.settingsBusy = false
      ztRender()
    }
  }

  async function testSettings() {
    ZT.settingsBusy = true
    ztRender()
    try {
      ZT.testResult = await api('/api/zentao/settings/test', { method: 'POST', body: '{}' })
    } catch (err) {
      ZT.testResult = { ok: false, message: err.message || '测试连接失败' }
    } finally {
      ZT.settingsBusy = false
      ztRender()
    }
  }

  function availableCLIExecutors(catalog) {
    const engines = Array.isArray(catalog?.engines) ? catalog.engines : []
    return engines
      .filter((engine) => engine && (engine.personal || engine.configured))
      .map((engine) => ({
        id: String(engine.id || '').trim(),
        name: engine.name || engine.id || '',
        missing: Boolean(engine.serverMissing),
        unavailable: Boolean(engine.unavailableReason),
        reason: engine.unavailableReason || '',
      }))
      .filter((engine) => engine.id)
  }

  function cliModelsFor(catalog, executorId) {
    const models = Array.isArray(catalog?.models) ? catalog.models : []
    return models
      .filter((m) => {
        const raw = String(m?.id || '')
        if (!raw || raw === 'default' || raw.endsWith(':default')) return false
        if (m.engine) return m.engine === executorId
        return raw.startsWith(executorId + ':')
      })
      .map((m) => ({
        id: String(m.id || '').replace(new RegExp('^' + executorId.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + ':'), ''),
        efforts: Array.isArray(m.efforts) ? m.efforts : [],
      }))
  }

  function preferredCLIModel(catalog, executorId, preferences) {
    const entries = cliModelsFor(catalog, executorId)
    const ids = entries.map((m) => m.id)
    const preferred = String(preferences?.model || '').trim()
    // Preserve the model chosen on another CLI when the new engine also offers
    // it, instead of silently dropping to the catalog's first model.
    if (preferred && ids.includes(preferred)) return preferred
    return ids[0] || ''
  }

  function preferredCLIEffort(catalog, executorId, model, preferences) {
    const effort = String(preferences?.effort || '').trim()
    if (!model || !effort) return ''
    if (preferences?.executor === executorId) return effort
    const entry = cliModelsFor(catalog, executorId).find((m) => m.id === model)
    if (!entry) return ''
    if (entry.efforts.length === 0) return effort
    return entry.efforts.includes(effort) ? effort : ''
  }

  async function fetchCLICatalog(force) {
    if (ZT.cliLoading) return
    ZT.cliLoading = true
    ZT.cliError = ''
    try {
      const catalog = await api('/api/assistant/models' + (force ? '?refresh=1' : ''), { silent: true })
      ZT.cliCatalog = catalog
      ZT.cliExecutors = availableCLIExecutors(catalog)
      const preferred = String(catalog?.preferences?.executor || '').trim()
      if (!ZT.cliId || !ZT.cliExecutors.some((item) => item.id === ZT.cliId)) {
        ZT.cliId = ZT.cliExecutors.some((item) => item.id === preferred)
          ? preferred
          : (ZT.cliExecutors[0]?.id || '')
      }
    } catch (err) {
      ZT.cliError = err.message || '读取 Coding CLI 列表失败'
    } finally {
      ZT.cliLoading = false
    }
  }

  async function switchCodingCLI(nextId) {
    if (!nextId || ZT.cliBusy) return
    const target = ZT.cliExecutors.find((item) => item.id === nextId)
    const user = currentUser()
    if (!target || !user?.id) return
    ZT.cliBusy = true
    ZT.cliError = ''
    ZT.cliId = nextId
    ztRender()
    try {
      const catalog = ZT.cliCatalog || await api('/api/assistant/models', { silent: true })
      const prefs = catalog.preferences || {}
      const model = preferredCLIModel(catalog, nextId, prefs)
      const defaults = {
        executor: nextId,
        model,
        effort: preferredCLIEffort(catalog, nextId, model, prefs),
        approval: prefs.approval || 'confirm',
      }
      if (!defaults.model) defaults.effort = ''
      await api(`/api/users/${encodeURIComponent(user.id)}/credentials`, {
        method: 'PUT',
        body: JSON.stringify({ assistantDefaults: defaults }),
      })
      ZT.cliCatalog = { ...catalog, preferences: defaults }
      if (typeof state !== 'undefined' && state.data) state.data.assistantDefaults = defaults
      toast(`Coding CLI 已切换为 ${target.name || target.id}`, 'ok')
    } catch (err) {
      ZT.cliError = err.message || '切换 Coding CLI 失败'
      toast(ZT.cliError, 'err')
      await fetchCLICatalog(true)
    } finally {
      ZT.cliBusy = false
      ztRender()
    }
  }

  async function refreshAll() {
    if (ZT.loading) return
    const refreshBtn = document.getElementById('ztRefresh')
    const restoreRefresh = refreshBtn ? beginButtonLoading(refreshBtn) : null
    ZT.loading = true
    ztRender()
    try {
      await ensureCatalog()
      await fetchSettings()
      await fetchProducts()
      if (ZT.settings?.configured) await fetchAutomation()
      pickDefaults()
      if (ZT.settings?.configured) await fetchUsers(true)
      await fetchBugs()
      if (currentUser()?.id) await fetchCLICatalog()
      ZT.loaded = true
      void fetchBranches(true)
    } finally {
      ZT.loading = false
      ztRender()
      if (restoreRefresh) restoreRefresh()
    }
  }

  async function assignSelected() {
    const selectedBugs = ZT.bugs.filter((bug) => ZT.selected.has(String(bug.id)))
    if (selectedBugs.length === 0) { toast('请先勾选需要处理的 Bug', 'info'); return }
    if (!ZT.projectId) { toast('请选择要归属的 LoopForge 项目', 'info'); return }
    if (!ZT.repositoryId) { toast('请选择目标代码仓库（如项目暂无仓库，请先导入 GitLab 项目或到项目配置里绑定仓库）', 'info'); return }
    const branch = ZT.targetBranch.trim()
    if (!branch) { toast('请先选择修改目标分支（不能使用 master/main 等生产分支）', 'info'); return }
    const selectedRepo = repositories().find((r) => r.id === ZT.repositoryId)
    if (isProtectedBranch(branch, selectedRepo)) {
      toast(`${branch} 是生产分支（master/main/仓库默认分支），不能用于自动修改或自动合并`, 'err')
      return
    }
    ZT.assignBusy = true
    ZT.result = null
    ztRender()
    const items = []
    try {
      for (const bug of selectedBugs) {
        const assignedBranch = ZT.strategy === 'shared_branch' ? branch : `bugfix/zentao-${bug.id}`
        const payload = {
          projectId: ZT.projectId,
          title: `[禅道 Bug #${bug.id}] ${bug.title}`,
          description: bugDescription(bug, branch, ZT.strategy, ZT.mergePolicy),
          kind: 'issue',
          repositoryId: ZT.repositoryId,
          editScope: parseEditScope(ZT.editScope),
        }
        if (ZT.workflowId) payload.workflowId = ZT.workflowId
        if (ZT.strategy === 'shared_branch') {
          payload.baseBranch = branch
          payload.mergePolicy = 'mr_only'
        } else {
          payload.targetBranch = branch
          payload.mergePolicy = requiresMergeApproval(branch, selectedRepo) ? 'mr_only' : normalizeMergePolicy(ZT.mergePolicy)
        }
        try {
          const issue = await api('/api/issues', { method: 'POST', body: JSON.stringify(payload) })
          let runId = ''
          let dispatchError = ''
          if (ZT.dispatchNow) {
            try {
              const task = await api(`/api/issues/${encodeURIComponent(issue.id)}/dispatch`, { method: 'POST', body: '{}' })
              runId = task?.runId || ''
            } catch (err) {
              dispatchError = err.message || '派发失败'
            }
          }
          items.push({ bugId: bug.id, title: bug.title, branch: assignedBranch, issueId: issue.id, runId, status: ZT.dispatchNow ? (dispatchError ? 'failed' : 'dispatched') : 'planned', error: dispatchError })
        } catch (err) {
          items.push({ bugId: bug.id, title: bug.title, branch: assignedBranch, issueId: '', runId: '', status: 'failed', error: err.message || '创建需求失败' })
        }
      }
      const failed = items.filter((item) => item.status === 'failed').length
      ZT.result = { items, at: Date.now(), strategy: ZT.strategy, branch }
      if (failed === 0) toast(ZT.dispatchNow ? `已派发 ${items.length} 个 Bug 到 LoopForge` : `已创建 ${items.length} 个修复任务`, 'ok')
      else if (failed === items.length) toast('全部派发失败，请查看右侧结果详情', 'err')
      else toast(`部分成功：${items.length - failed} 个已派发，${failed} 个失败`, 'warn')
      if (failed < items.length) ZT.selected.clear()
      if (typeof refreshIssues === 'function') refreshIssues().catch(() => {})
      scheduleResultPolling()
      if (items.some((item) => item.issueId)) void pollResultProgress()
    } finally {
      ZT.assignBusy = false
      ztRender()
    }
  }

  function scheduleResultPolling() {
    if (ZT.resultPollTimer) clearInterval(ZT.resultPollTimer)
    ZT.resultPollTimer = null
    const items = ZT.result?.items || []
    const active = items.some((item) => {
      if (!item.issueId) return false
      if (item.status !== 'dispatched') return false
      const phase = item.progress?.phase || 'running'
      return !['succeeded', 'failed', 'cancelled'].includes(phase)
    })
    if (!active) return
    ZT.resultPollTimer = setInterval(() => { if (!document.hidden) void pollResultProgress() }, 4000)
  }

  function resultPhase(item) {
    const phase = item.progress?.phase
    if (phase) return phase
    if (item.status === 'failed') return 'failed'
    if (item.status === 'dispatched') return 'running'
    return 'planned'
  }

  function summarizeRunProgress(item, issue, runs) {
    const list = Array.isArray(runs) ? runs : []
    const run = list.find((r) => r.id === item.runId) || list[0] || null
    if (!run) return { phase: 'running', label: item.status === 'planned' ? '已创建，尚未派发' : '等待运行启动', error: '' }
    const nodes = run.nodes || {}
    const wfNodes = run.workflowSnapshot?.nodes || []
    const nodeName = (id) => wfNodes.find((n) => n.id === id)?.name || id || '节点'
    const entries = Object.entries(nodes)
    const failed = entries.find(([, n]) => n?.status === 'failed')
    const waiting = entries.find(([, n]) => n?.status === 'waiting_approval' || n?.status === 'waiting')
    const running = entries.find(([, n]) => n?.status === 'running')
    const done = entries.filter(([, n]) => n?.status === 'succeeded').length
    const total = wfNodes.length || entries.length
    const status = String(run.status || '')
    let phase = 'running'
    let label = ''
    let error = ''
    if (status === 'failed' || failed) {
      phase = 'failed'
      label = failed ? `失败：${nodeName(failed[0])}` : '流程失败'
      error = failed?.[1]?.error || ''
    } else if (status === 'waiting' || waiting) {
      phase = 'waiting'
      label = waiting ? `等待你确认：${nodeName(waiting[0])}` : '等待你确认'
    } else if (status === 'succeeded') {
      phase = 'succeeded'
      label = `已完成 ${done}/${total} 个节点`
    } else if (status === 'cancelled') {
      phase = 'failed'
      label = '已取消'
    } else if (status === 'paused') {
      phase = 'waiting'
      label = '已暂停'
    } else {
      label = running ? `执行中：${nodeName(running[0])}（${done}/${total}）` : `执行中（${done}/${total}）`
    }
    const mrs = Array.isArray(issue?.deliveryMrs) ? issue.deliveryMrs : []
    const mr = mrs.find((m) => stateForMR(m) === 'opened' || stateForMR(m) === 'reopened') || mrs[0]
    const mrUrl = mr?.url || issue?.deliveryMrUrl || ''
    const mrState = mr?.state || issue?.deliveryMrState || ''
    if (mrUrl && phase === 'succeeded') label += ` · MR ${mrState || '已创建'}`
    return { phase, label, error, mrUrl, mrState, runStatus: status }
  }

  function stateForMR(mr) { return String(mr?.state || '').toLowerCase() }

  async function pollResultProgress() {
    if (ZT.resultPollBusy || !ZT.result) return
    if (!root()) { scheduleResultPolling(); return }
    ZT.resultPollBusy = true
    let changed = false
    try {
      await Promise.all((ZT.result.items || []).map(async (item) => {
        if (!item.issueId) return
        const phase = item.progress?.phase
        if (phase && ['succeeded', 'failed', 'cancelled'].includes(phase)) return
        try {
          const [detail, runs] = await Promise.all([
            api(`/api/issues/${encodeURIComponent(item.issueId)}`, { silent: true }),
            api(`/api/issues/${encodeURIComponent(item.issueId)}/runs`, { silent: true }),
          ])
          const issue = detail?.issue || detail || null
          item.progress = summarizeRunProgress(item, issue, runs)
          changed = true
        } catch (_) {
          // Keep the last known progress; the next poll retries.
        }
      }))
    } finally {
      ZT.resultPollBusy = false
      if (changed) renderResultOnly()
      scheduleResultPolling()
    }
  }

  function renderResultOnly() {
    const box = root()
    const host = box?.querySelector('[data-zt-result]')
    if (!host) return
    host.outerHTML = resultHTML()
    bindResultButtons()
  }

  function bindResultButtons() {
    const box = root()
    if (!box) return
    box.querySelectorAll('[data-zt-result-refresh]').forEach((el) => el.addEventListener('click', () => { void pollResultProgress() }))
  }

  function resultHTML() {
    if (!ZT.result) return ''
    const phaseLabels = { succeeded: '已完成', failed: '失败', waiting: '待你确认', running: '执行中', planned: '仅创建' }
    const phaseTones = { succeeded: 'success', failed: 'error', waiting: 'warn', running: 'accent', planned: 'neutral' }
    return `<div class="zt-result" data-zt-result>
      <div class="zt-result-head"><b>最近一次分配结果</b><span>${ZT.result.items.length} 条 <button type="button" class="zt-branch-retry" data-zt-result-refresh>刷新进度</button></span></div>
      <ul>${ZT.result.items.map((item) => {
        const phase = resultPhase(item)
        const prog = item.progress || {}
        const err = prog.error || item.error || ''
        const detailBits = [item.branch, prog.label].filter(Boolean)
        return `<li>
          <div><b>#${escapeHTML(String(item.bugId))} ${escapeHTML(item.title || '')}</b><small>${escapeHTML(detailBits.join(' · '))}</small></div>
          <span class="hui-badge" data-tone="${phaseTones[phase] || 'neutral'}" data-size="sm"><span class="hui-badge-label">${escapeHTML(phaseLabels[phase] || '执行中')}</span></span>
          ${item.issueId ? `<a href="#/issues?issueId=${encodeURIComponent(item.issueId)}" class="zt-issue-link">需求 ↗</a>` : ''}
          ${item.runId ? `<a href="#/runs/${encodeURIComponent(item.runId)}" class="zt-issue-link">运行 ↗</a>` : ''}
          ${prog.mrUrl ? `<a href="${escapeHTML(safeRunURL(prog.mrUrl))}" target="_blank" rel="noreferrer" class="zt-issue-link">MR${prog.mrState ? ' · ' + escapeHTML(prog.mrState) : ''} ↗</a>` : ''}
          ${err ? `<p class="zt-error">${escapeHTML(String(err).slice(0, 240))}</p>` : ''}
        </li>`
      }).join('')}</ul>
    </div>`
  }

  function safeRunURL(url) {
    const s = String(url || '').trim()
    return /^https?:\/\//i.test(s) ? s : ''
  }

  function settingsPanelHTML() {
    const s = ZT.settings || {}
    return `<section class="ff-zt-panel zt-settings-panel">
      <div class="zt-panel-head">
        <div>
          <b>禅道连接设置</b>
          <p>禅道 16+ REST API v1。密码保存后不回显，也可以使用环境变量 ZENTAO_BASE_URL / ZENTAO_ACCOUNT / ZENTAO_PASSWORD / ZENTAO_PRODUCT_ID。</p>
        </div>
        <span class="hui-badge" data-tone="${s.configured ? 'success' : 'warn'}">${s.configured ? '已配置' : '未配置'}</span>
      </div>
      <div class="zt-settings-grid">
        <label>禅道地址<input data-zt-setting-url value="${escapeHTML(s.baseUrl || '')}" placeholder="http://zentao.example.com:8080" /></label>
        <label>禅道账号<input data-zt-setting-account value="${escapeHTML(s.account || '')}" placeholder="admin" /></label>
        <label>禅道密码<input data-zt-setting-password type="password" autocomplete="off" placeholder="${s.hasPassword ? '留空保持不变（' + escapeHTML(s.passwordMasked || '') + '）' : '禅道登录密码'}" /></label>
        <label>默认禅道产品 ID<input data-zt-setting-product value="${escapeHTML(s.productId || '')}" placeholder="1" /></label>
      </div>
      <div class="zt-settings-actions">
        <button type="button" class="button primary small" data-zt-save ${ZT.settingsBusy ? 'disabled' : ''}>${ZT.settingsBusy ? '处理中…' : '保存配置'}</button>
        <button type="button" class="button ghost small" data-zt-test ${ZT.settingsBusy ? 'disabled' : ''}>测试连接</button>
        ${ZT.testResult ? `<span class="zt-test-result ${ZT.testResult.ok ? 'is-ok' : 'is-err'}">${escapeHTML(ZT.testResult.message || '')}</span>` : ''}
      </div>
    </section>`
  }

  function bugRowsHTML() {
    const rows = filteredBugs()
    if (rows.length === 0) {
      const mineHint = ZT.onlyMine && mineAccount()
        ? `当前只显示指派给「${escapeHTML(mineAccount())}」的 Bug，可取消勾选「只看指派给我的 Bug」查看全部。`
        : '当前产品/状态下没有 Bug。'
      return `<div class="zt-empty">${ZT.bugsError ? escapeHTML(ZT.bugsError) : mineHint}</div>`
    }
    return rows.map((bug) => {
      const id = String(bug.id)
      const checked = ZT.selected.has(id)
      const sevTone = bug.severity === '1' ? 'error' : bug.severity === '2' ? 'warn' : 'muted'
      return `<tr class="${checked ? 'is-selected' : ''}" data-zt-bug-row="${escapeHTML(id)}">
        <td><input type="checkbox" data-zt-select-bug="${escapeHTML(id)}" ${checked ? 'checked' : ''} aria-label="选择 Bug ${escapeHTML(id)}" /></td>
        <td class="zt-bug-id">#${escapeHTML(id)}</td>
        <td class="zt-bug-title">
          <div class="zt-bug-title-line"><b>${escapeHTML(bug.title || '')}</b>${String(bug.aiDescription || '').trim() ? '<span class="hui-badge" data-tone="accent" data-size="sm" title="已填写 AI 修复描述，派发时优先使用"><span class="hui-badge-label">AI 描述</span></span>' : ''}${bug.url ? `<a href="${escapeHTML(bug.url)}" target="_blank" rel="noreferrer" class="zt-bug-link" data-zt-external>禅道 ↗</a>` : ''}</div>
          ${bug.description && bug.description !== bug.title ? `<p>${escapeHTML(String(bug.description).slice(0, 140))}</p>` : ''}
        </td>
        <td><span class="hui-badge" data-tone="${sevTone}" data-size="sm"><span class="hui-badge-label">${escapeHTML(severityLabel(bug.severity))}</span></span></td>
        <td>${escapeHTML(priorityLabel(bug.priority))}</td>
        <td>${escapeHTML(statusLabel(bug.status))}</td>
        <td class="zt-muted">${escapeHTML(bug.assignedTo || '未指派')}</td>
        <td class="zt-row-more"><span class="zt-detail-cue">详情 →</span></td>
      </tr>`
    }).join('')
  }

  function bugListHTML() {
    const total = filteredBugs().length
    const mine = ZT.onlyMine && mineAccount()
    return `<div class="zt-list-head"><span>共 ${total} 条${ZT.selected.size ? ` · 已选 ${ZT.selected.size} 条` : ''}${mine ? ` · 仅指派给 ${escapeHTML(mineAccount())}` : ''}</span>${ZT.bugsError ? `<em class="zt-error">${escapeHTML(ZT.bugsError)}</em>` : ''}</div>
      ${filteredBugs().length === 0 ? bugRowsHTML() : `<div class="zt-table-wrap"><table class="zt-table">
        <thead><tr><th></th><th>编号</th><th>Bug 标题</th><th>严重程度</th><th>优先级</th><th>状态</th><th>指派给</th><th></th></tr></thead>
        <tbody>${bugRowsHTML()}</tbody>
      </table></div>`}`
  }

  function branchFieldHTML() {
    const branchList = Array.isArray(ZT.branches) ? ZT.branches : []
    const repo = repositories().find((item) => item.id === ZT.repositoryId)
    const branchChoices = []
    for (const name of branchList) {
      if (!isProtectedBranch(name, repo) && !branchChoices.includes(name)) branchChoices.push(name)
    }
    if (ZT.targetBranch && !isProtectedBranch(ZT.targetBranch, repo) && !branchChoices.includes(ZT.targetBranch)) branchChoices.unshift(ZT.targetBranch)
    const title = ZT.strategy === 'shared_branch' ? '修改目标分支（直接在该分支修改）' : '目标分支（新分支从此分支创建并合入）'
    return `<label class="zt-field">${title}
      <select data-zt-branch aria-label="目标分支" ${(ZT.branchesLoading || !ZT.repositoryId) ? 'disabled' : ''}>
        <option value="">${ZT.branchesLoading ? '正在读取远程分支…' : (ZT.repositoryId ? '请选择目标分支' : '请先选择目标仓库')}</option>
        ${branchChoices.map((name) => `<option value="${escapeHTML(name)}" ${name === ZT.targetBranch ? 'selected' : ''}>${escapeHTML(name)}</option>`).join('')}
      </select>
      ${ZT.branchesError ? `<span class="zt-error zt-branch-error">${escapeHTML(ZT.branchesError)} <button type="button" class="zt-branch-retry" data-zt-branch-retry>重试</button></span>` : ''}
      ${ZT.branchAuthHost ? `<div class="zt-branch-auth">
        <label>${escapeHTML(ZT.branchAuthHost)} Git 访问令牌
          <input type="password" autocomplete="off" data-zt-branch-token value="${escapeHTML(ZT.branchAuthToken)}" placeholder="glpat-...（权限至少 read_repository / write_repository）" />
        </label>
        <button type="button" class="button primary small" data-zt-branch-save-token ${ZT.branchAuthBusy ? 'disabled' : ''}>${ZT.branchAuthBusy ? '保存中…' : '保存令牌并读取分支'}</button>
      </div>` : ''}
      ${ZT.repositoryId && ZT.branchesLoaded && !ZT.branchesLoading && !ZT.branchesError && branchChoices.length === 0 ? '<span class="zt-hint">没有可用的非生产分支；master/main/仓库默认分支已隐藏，不能用于自动修改。</span>' : ''}
      ${branchChoices.length > 0 ? '<span class="zt-hint">master/main 与仓库默认分支不会出现在列表中；test/dev 等需审批分支也仅在人工确认后才能合并，严禁自动合并。</span>' : ''}
    </label>`
  }

  function bindBranchArea(host) {
    if (!host) return
    host.querySelectorAll('[data-zt-branch]').forEach((el) => el.addEventListener('change', (event) => {
      ZT.targetBranch = event.currentTarget.value
      const repo = repositories().find((item) => item.id === ZT.repositoryId)
      if (requiresMergeApproval(ZT.targetBranch, repo)) ZT.mergePolicy = 'mr_only'
      ztRender()
    }))
    host.querySelectorAll('[data-zt-branch-retry]').forEach((el) => el.addEventListener('click', () => { void fetchBranches(true) }))
    host.querySelectorAll('[data-zt-branch-token]').forEach((el) => el.addEventListener('input', (event) => { ZT.branchAuthToken = event.currentTarget.value }))
    host.querySelectorAll('[data-zt-branch-save-token]').forEach((el) => el.addEventListener('click', saveBranchToken))
  }

  function refreshBranchArea() {
    const host = root()?.querySelector('[data-zt-branch-area]')
    if (!host) {
      ztRender()
      return
    }
    host.innerHTML = branchFieldHTML()
    bindBranchArea(host)
  }

  function assignPanelHTML() {
    const pList = projects()
    const repoList = projectRepos(ZT.projectId)
    const wfList = projectWorkflows(ZT.projectId)
    const selectedCount = ZT.selected.size
    const selectedRepo = repositories().find((item) => item.id === ZT.repositoryId)
    const selectedAddress = String(selectedRepo?.webUrl || selectedRepo?.cloneUrl || selectedRepo?.gongfengProjectId || '')
    const isGitLab = /gitlab/i.test(selectedAddress)
    const selectedProject = pList.find((item) => item.id === ZT.projectId)
    const canManageRepo = !hasState() || !state.authRequired || isPlatformAdmin() ||
      (selectedProject && Number(selectedProject.ownerId) === Number(currentUser()?.id))
    const repoActions = selectedRepo && canManageRepo ? `<div class="zt-repo-actions">
        <button type="button" class="button ghost small" data-zt-repo-edit>重新配置仓库</button>
        <button type="button" class="button ghost small" data-zt-repo-delete>删除仓库</button>
      </div>` : ''
    return `<aside class="ff-zt-panel zt-assign-panel">
      <div class="zt-assign-head">
        <div>
          <span class="zt-eyebrow">BUG FIX PIPELINE</span>
          <b>任务分配</b>
          <p>把勾选的 Bug 安排到指定项目、仓库、分支与 Bug 修复 LOOP。人工验收通过后才会推送分支并创建 MR。</p>
        </div>
      </div>
      <div class="zt-selected-count${selectedCount ? ' has-selection' : ''}">
        <div class="zt-selected-main"><strong>${selectedCount}</strong><span>个 Bug 待分配</span></div>
        <span class="zt-selected-state">${selectedCount ? '已选择' : '请先勾选 Bug'}</span>
      </div>
      <section class="zt-form-section">
        <div class="zt-section-head"><span>01</span><b>派发目标</b><small>项目、仓库与执行 LOOP</small></div>
        <label class="zt-field">LoopForge 项目
          <select data-zt-project ${pList.length === 0 ? 'disabled' : ''}>${pList.length === 0 ? '<option value="">暂无可用项目</option>' : pList.map((p) => `<option value="${escapeHTML(p.id)}" ${p.id === ZT.projectId ? 'selected' : ''}>${escapeHTML(p.name || p.id)}</option>`).join('')}</select>
        </label>
        <label class="zt-field">目标仓库
          <select data-zt-repo ${repoList.length === 0 ? 'disabled' : ''}>${repoList.length === 0 ? '<option value="">当前项目暂无仓库，请先导入 GitLab 项目</option>' : repoList.map((r) => `<option value="${escapeHTML(r.id)}" ${r.id === ZT.repositoryId ? 'selected' : ''}>${escapeHTML(r.name || r.id)}（默认分支 ${escapeHTML(r.defaultBranch || 'main')}）</option>`).join('')}</select>
        </label>
        ${repoActions}
        <button type="button" class="button ghost small zt-import-inline" data-zt-import-gitlab>+ 从 GitLab 导入项目到 LoopForge</button>
        <label class="zt-field">Bug 修复 LOOP
          <select data-zt-workflow ${wfList.length === 0 ? 'disabled' : ''}>${wfList.length === 0 ? '<option value="">暂无可用 LOOP</option>' : wfList.map((w) => `<option value="${escapeHTML(w.id)}" ${w.id === ZT.workflowId ? 'selected' : ''}>${escapeHTML(workflowOptionLabel(w))}</option>`).join('')}</select>
        </label>
        <div class="zt-field">
          <span>Coding CLI</span>
          <select data-zt-cli aria-label="选择 Coding CLI" ${(ZT.cliLoading || ZT.cliExecutors.length === 0 || ZT.cliBusy) ? 'disabled' : ''}>
            ${ZT.cliLoading ? '<option value="">正在读取可用 CLI…</option>' : (ZT.cliExecutors.length === 0 ? '<option value="">未检测到已配置 CLI</option>' : ZT.cliExecutors.map((engine) => `<option value="${escapeHTML(engine.id)}" ${engine.id === ZT.cliId ? 'selected' : ''}>${escapeHTML(engine.name || engine.id)}${engine.missing ? '（未安装）' : ''}</option>`).join(''))}
          </select>
          ${ZT.cliError ? `<span class="zt-error zt-branch-error">${escapeHTML(ZT.cliError)} <button type="button" class="zt-branch-retry" data-zt-cli-retry>重试</button></span>` : ''}
          <span class="zt-hint">切换后作为你的默认 Coding CLI，影响后续新派发任务；正在运行的任务不变。${ZT.cliExecutors.length <= 1 ? ' 当前仅检测到 1 个可用 CLI，可在个人配置中添加 Claude Code / OpenCode 等。' : ''}</span>
          <button type="button" class="zt-branch-retry zt-cli-settings" data-zt-cli-settings>管理 CLI 凭据</button>
        </div>
      </section>
      <section class="zt-form-section">
        <div class="zt-section-head"><span>02</span><b>分支与修改范围</b><small>控制修复分支、合并策略与可编辑范围</small></div>
        <div class="zt-strategy" role="radiogroup" aria-label="分支安排策略">
          <label class="${ZT.strategy === 'shared_branch' ? 'is-active' : ''}"><input type="radio" name="zt-strategy" value="shared_branch" ${ZT.strategy === 'shared_branch' ? 'checked' : ''} /><span><b>多个 Bug 合并到一个指定分支</b><small>全部 Bug 在同一个已有工作分支上修改（baseBranch）。</small></span></label>
          <label class="${ZT.strategy === 'per_bug_branch' ? 'is-active' : ''}"><input type="radio" name="zt-strategy" value="per_bug_branch" ${ZT.strategy === 'per_bug_branch' ? 'checked' : ''} /><span><b>每个 Bug 独立分支</b><small>每个 Bug 从配置的目标分支新建独立修复分支并合入该分支。</small></span></label>
        </div>
        <div class="zt-branch-area" data-zt-branch-area>${branchFieldHTML()}</div>
        ${ZT.strategy === 'per_bug_branch' ? (() => {
          const selectedRepo = repositories().find((item) => item.id === ZT.repositoryId)
          const mergeApproval = requiresMergeApproval(ZT.targetBranch, selectedRepo)
          const currentPolicy = mergeApproval ? 'mr_only' : normalizeMergePolicy(ZT.mergePolicy)
          return `<div class="zt-field">
            <span>合并策略</span>
            <div class="zt-strategy" role="radiogroup" aria-label="合并策略">
              <label class="${currentPolicy === 'mr_only' ? 'is-active' : ''}"><input type="radio" name="zt-merge-policy" value="mr_only" ${currentPolicy === 'mr_only' ? 'checked' : ''} /><span><b>仅创建 MR，不自动合并</b><small>先人工验收，再创建 MR，必须由你确认后再合并。test/dev/master/main 等分支必须使用此策略。</small></span></label>
              <label class="${currentPolicy === 'auto_merge_target' ? 'is-active' : ''}"><input type="radio" name="zt-merge-policy" value="auto_merge_target" ${currentPolicy === 'auto_merge_target' ? 'checked' : ''} ${mergeApproval ? 'disabled' : ''} /><span><b>自动合并到指定目标分支</b><small>仅限需审批分支之外的自定义分支；test/dev/develop/qa/master/main 与仓库默认分支严禁自动合并。</small></span></label>
            </div>
          </div>`
        })() : '<p class="zt-hint">共享分支模式：人工验收通过后才会提交推送；MR 指向仓库默认主分支，test/dev/master/main 与仓库默认分支严禁自动合并，合并必须人工确认。</p>'}
        <label class="zt-field">允许 AI 修改的文件/目录（可选）
          <textarea data-zt-edit-scope rows="2" placeholder="每行一个相对路径或目录，例如 src/components/ColConfig/ 或 src/views/x/index.vue；留空表示不限制">${escapeHTML(ZT.editScope || '')}</textarea>
          <span class="zt-hint">填写后 AI 只能修改这些文件或目录；范围外改动会被门禁拦截。人工验收时会明确展示 AI 实际修改的文件清单与代码差异，确认后才会推送分支并创建 MR。</span>
        </label>
        ${isGitLab ? `<p class="zt-hint">GitLab 仓库：已识别为 GitLab，本地已预装 glab CLI。请先配置该 GitLab 主机的访问令牌（权限至少 api / read_repository / write_repository）。</p>` : ''}
      </section>
      <div class="zt-assign-footer">
        <label class="zt-check zt-dispatch-toggle"><input type="checkbox" data-zt-dispatch ${ZT.dispatchNow ? 'checked' : ''} /><span>创建后立即派发到 LoopForge</span></label>
        <button type="button" class="button primary zt-assign-btn" data-zt-assign ${(!selectedCount || ZT.assignBusy || ZT.cliBusy || pList.length === 0) ? 'disabled' : ''}>${ZT.assignBusy ? '正在派发…' : (ZT.cliBusy ? '正在切换 Coding CLI…' : (ZT.dispatchNow ? `派发 ${selectedCount} 个 Bug 去修复` : `创建 ${selectedCount} 个修复任务`))}</button>
        ${resultHTML()}
      </div>
    </aside>`
  }

  function automationPanelHTML() {
    const cfg = ZT.automation || {}
    const repo = repositories().find((item) => item.id === ZT.repositoryId)
    const project = projects().find((item) => item.id === ZT.projectId)
    const workflow = projectWorkflows(ZT.projectId).find((item) => item.id === ZT.workflowId)
    const lastStatus = { success: '成功', partial: '部分成功', failed: '失败' }[cfg.lastRunStatus] || '尚未运行'
    const lastStatusClass = cfg.lastRunStatus || 'none'
    const lastAt = cfg.lastRunAt ? new Date(cfg.lastRunAt).toLocaleString() : '—'
    const statusOptions = [
      ['active', '激活'], ['feedback', '反馈'], ['resolved', '已修改（已解决）'], ['closed', '已关闭'], ['postponed', '延期'], ['all', '全部状态'],
    ]
    const configItems = [
      { label: 'LoopForge 项目', value: project?.name || project?.id || '未选项目' },
      { label: '目标仓库', value: repo?.name || repo?.id || '未选仓库' },
      { label: 'Bug 修复 LOOP', value: workflow?.name || workflow?.id || '未选 LOOP' },
      { label: '目标分支', value: ZT.targetBranch || '未选目标分支' },
      { label: '修改范围', value: parseEditScope(ZT.editScope).length ? parseEditScope(ZT.editScope).join('、') : '不限制' },
      { label: '分支安排', value: ZT.strategy === 'shared_branch' ? '共享分支' : (normalizeMergePolicy(ZT.mergePolicy) === 'auto_merge_target' ? '独立分支 · 自动合并到目标分支' : '独立分支 · 仅创建 MR') },
      { label: 'Coding CLI', value: ZT.cliExecutors.find((item) => item.id === ZT.cliId)?.name || ZT.cliId || '默认' },
    ]
    return `<section class="ff-zt-panel zt-automation-panel">
      <div class="zt-auto-head">
        <div class="zt-auto-title">
          <span class="zt-eyebrow">SCHEDULED DISPATCH</span>
          <b>定时派活</b>
          <p>服务端定时扫描禅道 Bug，自动创建需求并派发 Bug 修复 LOOP。使用右侧当前项目、仓库、LOOP、目标分支与合并策略。</p>
        </div>
        <div class="zt-auto-head-controls">
          <span class="hui-badge" data-tone="${ZT.automationEnabled ? 'success' : 'muted'}">${ZT.automationEnabled ? '已启用' : '未启用'}</span>
          <label class="zt-auto-switch"><span>启用定时派活</span><input type="checkbox" class="hui-switch" data-zt-auto-enabled ${ZT.automationEnabled ? 'checked' : ''} /></label>
        </div>
      </div>
      <div class="zt-auto-grid">
        <label class="zt-auto-field"><span>轮询间隔</span><div class="zt-auto-input"><input type="number" min="1" max="1440" data-zt-auto-interval value="${escapeHTML(String(ZT.automationIntervalMinutes || 5))}" /><em>分钟</em></div></label>
        <label class="zt-auto-field"><span>单次最多派发</span><div class="zt-auto-input"><input type="number" min="1" max="20" data-zt-auto-max value="${escapeHTML(String(ZT.automationMaxPerRun || 3))}" /><em>个 Bug</em></div></label>
        <label class="zt-auto-field"><span>扫描 Bug 状态</span><select data-zt-auto-status>${statusOptions.map(([value, label]) => `<option value="${value}" ${value === ZT.automationStatus ? 'selected' : ''}>${label}</option>`).join('')}</select></label>
      </div>
      <div class="zt-auto-config">
        <div class="zt-auto-config-head"><b>当前预配置</b><span>来自右侧任务分配面板</span></div>
        <div class="zt-auto-config-grid">${configItems.map((item) => `<div class="zt-config-item"><span>${escapeHTML(item.label)}</span><b title="${escapeHTML(item.value)}">${escapeHTML(item.value)}</b></div>`).join('')}</div>
      </div>
      <div class="zt-auto-note">
        <span class="zt-auto-note-tag">审批闭环</span>
        <p>master/main/test/dev/develop/qa 与仓库默认分支禁止自动合并，必须人工确认；极简修复 LOOP 先经人工验收，通过后才提交推送并创建 MR，合并必须人工审批。</p>
      </div>
      <div class="zt-auto-footer">
        <div class="zt-auto-actions">
          <button type="button" class="button primary small" data-zt-auto-save ${ZT.automationBusy ? 'disabled' : ''}>${ZT.automationBusy ? '保存中…' : '保存定时派活配置'}</button>
          <button type="button" class="button ghost small" data-zt-auto-run ${ZT.automationRunning ? 'disabled' : ''}>${ZT.automationRunning ? '运行中…' : '立即运行一次'}</button>
        </div>
        <div class="zt-auto-last">
          <div class="zt-auto-last-line"><span class="zt-last-label">上次运行</span><b class="zt-last-status is-${escapeHTML(lastStatusClass)}">${escapeHTML(lastStatus)}</b><span class="zt-last-time">${escapeHTML(lastAt)}</span></div>
          ${cfg.lastRunMessage ? `<p class="zt-last-message" title="${escapeHTML(String(cfg.lastRunMessage))}">${escapeHTML(String(cfg.lastRunMessage).slice(0, 500))}</p>` : ''}
        </div>
      </div>
      ${ZT.automationError ? `<p class="zt-error">${escapeHTML(ZT.automationError)}</p>` : ''}
    </section>`
  }

  function ztRender() {
    const box = root()
    if (!box) return
    if (ZT.loading && !ZT.loaded) {
      box.innerHTML = `<div class="ff-zt-panel zt-empty">正在读取禅道配置与 Bug 列表…</div>`
      ztBind()
      return
    }
    const configured = !!ZT.settings?.configured
    const parts = []
    if (!configured || ZT.settingsOpen) parts.push(settingsPanelHTML())
    if (!configured) {
      parts.push(`<div class="ff-zt-panel zt-empty"><b>还没有配置禅道连接</b><p>请先在上方填写禅道地址、账号、密码并保存，之后即可读取产品与指派给你的 Bug 列表。</p></div>`)
    } else {
      parts.push(automationPanelHTML())
      parts.push(`<div class="zt-toolbar">
        <label class="zt-toolbar-search"><span>产品</span><select data-zt-product aria-label="选择禅道产品" ${ZT.products.length === 0 ? 'disabled' : ''}>${ZT.products.length === 0 ? '<option value="">暂无禅道产品</option>' : ZT.products.map((p) => `<option value="${escapeHTML(String(p.id))}" ${String(p.id) === String(ZT.productId) ? 'selected' : ''}>${escapeHTML(p.name || ('产品 ' + p.id))}（#${escapeHTML(String(p.id))}）</option>`).join('')}</select></label>
        <label class="zt-toolbar-search"><span>状态</span><select data-zt-status aria-label="按状态筛选"><option value="all" ${ZT.statusFilter === 'all' ? 'selected' : ''}>全部状态</option><option value="active" ${ZT.statusFilter === 'active' ? 'selected' : ''}>激活</option><option value="resolved" ${ZT.statusFilter === 'resolved' ? 'selected' : ''}>已修改（已解决）</option><option value="closed" ${ZT.statusFilter === 'closed' ? 'selected' : ''}>已关闭</option></select></label>
        <label class="zt-toolbar-search is-grow"><span>搜索</span><input data-zt-search type="search" value="${escapeHTML(ZT.search)}" placeholder="搜索 Bug 编号或标题…" aria-label="搜索 Bug" /></label>
        <label class="zt-mine-toggle"><input type="checkbox" data-zt-only-mine ${ZT.onlyMine ? 'checked' : ''} /><span>只看指派给我的 Bug${ZT.settings?.account ? `（${escapeHTML(ZT.settings.account)}）` : ''}</span></label>
        ${ZT.productsError ? `<em class="zt-error">${escapeHTML(ZT.productsError)}</em>` : ''}
      </div>
      <div class="zt-layout">
        <section class="ff-zt-panel zt-list-panel" id="ztBugList">${bugListHTML()}</section>
        ${assignPanelHTML()}
      </div>`)
    }
    box.innerHTML = parts.join('')
    ztBind()
  }

  function ztBind() {
    const box = root()
    if (!box) return
    const on = (selector, event, handler) => box.querySelectorAll(selector).forEach((el) => el.addEventListener(event, handler))
    on('[data-zt-save]', 'click', saveSettings)
    on('[data-zt-test]', 'click', testSettings)
    on('[data-zt-select-bug]', 'change', (event) => {
      event.stopPropagation()
      const id = String(event.currentTarget.dataset.ztSelectBug)
      if (event.currentTarget.checked) ZT.selected.add(id)
      else ZT.selected.delete(id)
      ztRender()
    })
    on('tr[data-zt-bug-row]', 'click', (event) => {
      if (event.target.closest('input, a, button, label')) return
      openBugDrawer(String(event.currentTarget.dataset.ztBugRow))
    })
    on('[data-zt-product]', 'change', async (event) => {
      ZT.productId = event.currentTarget.value
      ZT.selected.clear()
      ZT.bugs = []
      ztRender()
      if (ZT.productId) {
        void api('/api/zentao/settings/product', {
          method: 'PUT',
          body: JSON.stringify({ productId: ZT.productId }),
          silent: true,
        }).then((settings) => {
          if (settings && typeof settings === 'object') ZT.settings = { ...(ZT.settings || {}), ...settings }
        }).catch(() => {})
      }
      await fetchBugs()
      ztRender()
    })
    on('[data-zt-status]', 'change', async (event) => {
      ZT.statusFilter = event.currentTarget.value
      ZT.selected.clear()
      ztRender()
      await fetchBugs()
      ztRender()
    })
    on('[data-zt-only-mine]', 'change', (event) => {
      ZT.onlyMine = event.currentTarget.checked
      const live = new Set(filteredBugs().map((b) => String(b.id)))
      ZT.selected = new Set([...ZT.selected].filter((id) => live.has(id)))
      ztRender()
    })
    on('[data-zt-search]', 'input', (event) => {
      ZT.search = event.currentTarget.value
      const list = box.querySelector('#ztBugList')
      if (list) list.innerHTML = bugListHTML()
      ztBindListOnly()
    })
    on('[data-zt-project]', 'change', (event) => {
      ZT.projectId = event.currentTarget.value
      ZT.repositoryId = ''
      ZT.workflowId = ''
      ZT.targetBranch = ''
      clearBranches()
      pickDefaults()
      ztRender()
      void fetchBranches(true)
    })
    on('[data-zt-repo]', 'change', (event) => {
      ZT.repositoryId = event.currentTarget.value
      ZT.targetBranch = ''
      clearBranches()
      ztRender()
      void fetchBranches(true)
    })
    on('[data-zt-workflow]', 'change', (event) => { ZT.workflowId = event.currentTarget.value; ztRender() })
    on('[data-zt-auto-enabled]', 'change', (event) => { ZT.automationEnabled = event.currentTarget.checked; ztRender() })
    on('[data-zt-auto-interval]', 'input', (event) => { ZT.automationIntervalMinutes = Number(event.currentTarget.value) || 5 })
    on('[data-zt-auto-max]', 'input', (event) => { ZT.automationMaxPerRun = Number(event.currentTarget.value) || 3 })
    on('[data-zt-auto-status]', 'change', (event) => { ZT.automationStatus = event.currentTarget.value })
    on('[data-zt-auto-save]', 'click', () => { void saveAutomationConfig() })
    on('[data-zt-auto-run]', 'click', () => { void runAutomationNow() })
    on('[data-zt-cli]', 'change', (event) => { void switchCodingCLI(event.currentTarget.value) })
    on('[data-zt-cli-retry]', 'click', async () => { await fetchCLICatalog(true); ztRender() })
    on('[data-zt-cli-settings]', 'click', () => {
      if (typeof gotoCredential === 'function') gotoCredential('executors')
      else if (typeof switchView === 'function') switchView('settings')
    })
    on('input[name="zt-strategy"]', 'change', (event) => {
      ZT.strategy = event.currentTarget.value
      if (ZT.strategy === 'shared_branch') ZT.mergePolicy = 'mr_only'
      ztRender()
    })
    on('input[name="zt-merge-policy"]', 'change', (event) => { ZT.mergePolicy = normalizeMergePolicy(event.currentTarget.value); ztRender() })
    on('[data-zt-branch]', 'change', (event) => {
      ZT.targetBranch = event.currentTarget.value
      const repo = repositories().find((item) => item.id === ZT.repositoryId)
      if (requiresMergeApproval(ZT.targetBranch, repo)) ZT.mergePolicy = 'mr_only'
      ztRender()
    })
    on('[data-zt-edit-scope]', 'input', (event) => { ZT.editScope = event.currentTarget.value })
    on('[data-zt-branch-retry]', 'click', () => { void fetchBranches(true) })
    on('[data-zt-branch-token]', 'input', (event) => { ZT.branchAuthToken = event.currentTarget.value })
    on('[data-zt-branch-save-token]', 'click', saveBranchToken)
    on('[data-zt-dispatch]', 'change', (event) => { ZT.dispatchNow = event.currentTarget.checked; ztRender() })
    on('[data-zt-assign]', 'click', assignSelected)
    bindResultButtons()
    on('[data-zt-import-gitlab]', 'click', openImportModal)
    on('[data-zt-repo-edit]', 'click', openRepoEditModal)
    on('[data-zt-repo-delete]', 'click', deleteSelectedRepo)
  }

  function ztBindListOnly() {
    const box = root()
    if (!box) return
    box.querySelectorAll('[data-zt-select-bug]').forEach((el) => {
      el.addEventListener('change', (event) => {
        event.stopPropagation()
        const id = String(event.currentTarget.dataset.ztSelectBug)
        if (event.currentTarget.checked) ZT.selected.add(id)
        else ZT.selected.delete(id)
        ztRender()
      })
    })
    box.querySelectorAll('tr[data-zt-bug-row]').forEach((el) => {
      el.addEventListener('click', (event) => {
        if (event.target.closest('input, a, button, label')) return
        openBugDrawer(String(el.dataset.ztBugRow))
      })
    })
  }

  /* ------------------------------ Bug 详情抽屉 ------------------------------ */
  function findBug(id) {
    return ZT.bugs.find((bug) => String(bug.id) === String(id)) || ZT.drawer?.bug || null
  }

  function userOptionsHTML(selected, placeholder) {
    const chosen = String(selected || '')
    const seen = new Set()
    const options = []
    if (placeholder) options.push(`<option value="">${escapeHTML(placeholder)}</option>`)
    if (chosen && !ZT.users.some((user) => String(user?.account || '') === chosen)) {
      options.push(`<option value="${escapeHTML(chosen)}" selected>${escapeHTML(chosen)}</option>`)
      seen.add(chosen)
    }
    for (const user of ZT.users) {
      const account = String(user?.account || '').trim()
      if (!account || seen.has(account)) continue
      seen.add(account)
      const realname = String(user?.realname || '').trim()
      const label = realname && realname !== account ? `${realname}（${account}）` : account
      options.push(`<option value="${escapeHTML(account)}" ${account === chosen ? 'selected' : ''}>${escapeHTML(label)}</option>`)
    }
    return options.join('')
  }

  function userLoadNoticeHTML() {
    if (ZT.usersLoading) return '<p class="zt-hint">正在读取禅道用户列表…</p>'
    if (ZT.usersError) return `<p class="zt-hint zt-error">读取用户列表失败：${escapeHTML(ZT.usersError)}</p>`
    return ''
  }

  function bugActionFormHTML(action, bug) {
    const d = ZT.drawer
    const busy = Boolean(d?.busy)
    const dis = busy ? 'disabled' : ''
    const draft = d?.actionDraft || {}
    const picked = (name, fallback = '') => draft[name] !== undefined ? draft[name] : fallback
    const text = (name, fallback = '') => escapeHTML(String(picked(name, fallback)))
    const listText = (name, fallback = []) => {
      const value = picked(name, fallback)
      return escapeHTML(Array.isArray(value) ? value.join(', ') : String(value || ''))
    }
    let fields = ''
    if (action === 'comment') {
      fields = `<label class="zt-field">评论内容<textarea data-zt-action-field="comment" rows="4" ${dis} placeholder="填写要追加到禅道 Bug 的评论…">${text('comment')}</textarea></label>`
    } else if (action === 'close') {
      fields = `<label class="zt-field">关闭备注<textarea data-zt-action-field="comment" rows="4" ${dis} placeholder="可选，填写关闭说明…">${text('comment')}</textarea></label>
        <p class="zt-hint">关闭后如需恢复，可通过“激活”重新打开。</p>`
    } else if (action === 'assign') {
      fields = `<label class="zt-field">指派给<select data-zt-action-field="assignedTo" ${dis}>${userOptionsHTML(picked('assignedTo', bug.assignedTo), '请选择处理人')}</select></label>
        <label class="zt-field">抄送账号（可选）<input data-zt-action-field="mailto" ${dis} placeholder="多个账号用逗号分隔" value="${listText('mailto')}" /></label>
        <label class="zt-field">备注<textarea data-zt-action-field="comment" rows="3" ${dis} placeholder="可选">${text('comment')}</textarea></label>
        ${userLoadNoticeHTML()}`
    } else if (action === 'resolve') {
      const resolution = String(picked('resolution', 'fixed'))
      const options = Object.entries(RESOLUTION).map(([value, label]) => `<option value="${escapeHTML(value)}" ${value === resolution ? 'selected' : ''}>${escapeHTML(label)}</option>`).join('')
      const duplicateHidden = resolution === 'duplicate' ? '' : ' hidden'
      fields = `<label class="zt-field">解决方案<select data-zt-action-field="resolution" ${dis}>${options}</select></label>
        <label class="zt-field" data-zt-duplicate-wrap${duplicateHidden}>重复 Bug 编号<input data-zt-action-field="duplicateBug" ${dis} placeholder="例如 8010" value="${text('duplicateBug')}" /></label>
        <label class="zt-field">解决版本（可选）<input data-zt-action-field="resolvedBuild" ${dis} placeholder="例如 trunk 或版本号" value="${text('resolvedBuild')}" /></label>
        <label class="zt-field">重新指派给（可选）<select data-zt-action-field="assignedTo" ${dis}>${userOptionsHTML(picked('assignedTo', ''), '默认指派给 Bug 创建人')}</select></label>
        <label class="zt-field">备注<textarea data-zt-action-field="comment" rows="3" ${dis} placeholder="可选，填写解决说明…">${text('comment')}</textarea></label>
        ${userLoadNoticeHTML()}`
    } else if (action === 'confirm') {
      const pri = String(picked('pri', bug.priority || ''))
      const bugType = String(picked('type', bug.type || ''))
      const priOptions = ['1', '2', '3', '4'].map((value) => `<option value="${value}" ${pri === value ? 'selected' : ''}>${escapeHTML(priorityLabel(value))}</option>`).join('')
      const typeOptions = Object.entries(BUG_TYPE).map(([value, label]) => `<option value="${escapeHTML(value)}" ${bugType === value ? 'selected' : ''}>${escapeHTML(label)}</option>`).join('')
      fields = `<label class="zt-field">指派给<select data-zt-action-field="assignedTo" ${dis}>${userOptionsHTML(picked('assignedTo', bug.assignedTo), '请选择处理人')}</select></label>
        <div class="zt-action-grid">
          <label class="zt-field">优先级<select data-zt-action-field="pri" ${dis}>${priOptions}</select></label>
          <label class="zt-field">Bug 类型<select data-zt-action-field="type" ${dis}>${typeOptions}</select></label>
        </div>
        <label class="zt-field">抄送账号（可选）<input data-zt-action-field="mailto" ${dis} placeholder="多个账号用逗号分隔" value="${listText('mailto')}" /></label>
        <label class="zt-field">备注<textarea data-zt-action-field="comment" rows="3" ${dis} placeholder="可选">${text('comment')}</textarea></label>
        ${userLoadNoticeHTML()}`
    } else if (action === 'active') {
      fields = `<label class="zt-field">指派给<select data-zt-action-field="assignedTo" ${dis}>${userOptionsHTML(picked('assignedTo', bug.resolvedBy || bug.assignedTo || ''), '请选择处理人')}</select></label>
        <label class="zt-field">影响版本（可选）<input data-zt-action-field="openedBuild" ${dis} placeholder="例如 trunk，多个用逗号分隔" value="${listText('openedBuild')}" /></label>
        <label class="zt-field">激活原因 / 备注<textarea data-zt-action-field="comment" rows="4" ${dis} placeholder="说明为什么重新激活…">${text('comment')}</textarea></label>
        ${userLoadNoticeHTML()}`
    }
    const meta = BUG_ACTION_META[action]
    return `<form class="zt-action-form" data-zt-action-form>
      <div class="zt-action-form-head"><b>${escapeHTML(meta?.label || '操作')}</b><button type="button" class="zt-branch-retry" data-zt-action-cancel ${dis}>收起</button></div>
      ${fields}
      <div class="zt-action-form-foot">
        <button type="button" class="button primary small" data-zt-action-submit ${dis}>${busy ? '提交中…' : `提交${escapeHTML(meta?.label || '')}`}</button>
      </div>
    </form>`
  }

  function bugActionsHTML(bug) {
    const d = ZT.drawer
    const status = String(bug.status || '')
    const isActive = !status || status === 'active' || status === 'feedback'
    const isResolved = status === 'resolved'
    const isClosed = status === 'closed'
    const ops = [['comment', '评论']]
    if (!isClosed) ops.push(['assign', '指派'])
    if (isActive) ops.push(['resolve', '解决'])
    if (!isClosed) ops.push(['close', '关闭'])
    if (isActive) ops.push(['confirm', '确认'])
    if (isResolved || isClosed) ops.push(['active', '激活'])
    const buttons = ops.map(([action, label]) => `<button type="button" class="button ${d?.action === action ? 'primary' : 'ghost'} small" data-zt-action-open="${action}" ${d?.busy ? 'disabled' : ''}>${label}</button>`).join('')
    const form = d?.action && BUG_ACTION_META[d.action] ? bugActionFormHTML(d.action, bug) : ''
    return `<section class="zt-drawer-section zt-actions-section">
      <h3>Bug 操作</h3>
      <div class="zt-action-buttons">${buttons}</div>
      ${d?.actionError ? `<p class="zt-error zt-action-message">${escapeHTML(d.actionError)}</p>` : ''}
      ${d?.notice ? `<p class="zt-success zt-action-message">${escapeHTML(d.notice)}</p>` : ''}
      ${form}
      <p class="zt-hint">操作会立即写入真实禅道，提交前会二次确认。“解决”可标记为已修改（fixed）；“关闭”只能由你本人手动点击并确认，平台自动化不会自动关闭 Bug。</p>
    </section>`
  }

  function parseAccountList(value) {
    return String(value || '').split(/[\s,，;；]+/).map((item) => item.trim()).filter(Boolean)
  }

  function collectBugActionPayload(action) {
    const host = document.getElementById('ztBugDrawer')
    const field = (name) => String(host?.querySelector(`[data-zt-action-field="${name}"]`)?.value || '').trim()
    if (action === 'comment' || action === 'close') return { comment: field('comment') }
    if (action === 'assign') {
      return { assignedTo: field('assignedTo'), mailto: parseAccountList(field('mailto')), comment: field('comment') }
    }
    if (action === 'resolve') {
      const resolution = field('resolution')
      const payload = {
        resolution,
        resolvedBuild: field('resolvedBuild'),
        assignedTo: field('assignedTo'),
        comment: field('comment'),
      }
      if (resolution === 'duplicate') payload.duplicateBug = field('duplicateBug')
      return payload
    }
    if (action === 'confirm') {
      return { assignedTo: field('assignedTo'), pri: field('pri'), type: field('type'), mailto: parseAccountList(field('mailto')), comment: field('comment') }
    }
    if (action === 'active') {
      return { assignedTo: field('assignedTo'), openedBuild: parseAccountList(field('openedBuild')), comment: field('comment') }
    }
    return {}
  }

  function validateBugActionPayload(action, payload, bug) {
    if (action === 'comment' && !payload.comment) return '请填写评论内容'
    if (String(payload.comment || '').length > 5000) return '备注/评论内容不能超过 5000 字'
    if (action === 'assign' && !payload.assignedTo) return '请选择指派给谁'
    if (action === 'resolve') {
      if (!payload.resolution) return '请选择解决方案'
      if (payload.resolution === 'duplicate') {
        if (!/^[0-9]+$/.test(String(payload.duplicateBug || ''))) return '解决为重复 Bug 时必须填写重复的 Bug 编号'
        if (String(payload.duplicateBug) === String(bug.id || ZT.drawer?.id || '')) return '不能把 Bug 关联为重复自身'
      }
    }
    if (action === 'confirm' && !payload.assignedTo) return '请选择指派给谁'
    return ''
  }

  function describeBugAction(action, payload) {
    if (action === 'assign') return `指派给 ${payload.assignedTo}`
    if (action === 'resolve') {
      const duplicate = payload.resolution === 'duplicate' ? `（重复 Bug #${payload.duplicateBug}）` : ''
      return `解决方案：${resolutionLabel(payload.resolution)}${duplicate}`
    }
    if (action === 'confirm') return `指派给 ${payload.assignedTo} · 优先级 ${priorityLabel(payload.pri)} · 类型 ${bugTypeLabel(payload.type)}`
    if (action === 'active') return payload.assignedTo ? `指派给 ${payload.assignedTo}` : '重新激活该 Bug'
    if (action === 'close') return '关闭该 Bug'
    return '追加一条评论'
  }

  function mergeBugIntoList(bug) {
    if (!bug || !bug.id) return
    const index = ZT.bugs.findIndex((item) => String(item.id) === String(bug.id))
    if (index >= 0) ZT.bugs[index] = { ...ZT.bugs[index], ...bug }
  }

  async function submitBugAction(action) {
    const d = ZT.drawer
    if (!d || d.busy) return
    const meta = BUG_ACTION_META[action]
    if (!meta) return
    const bug = { ...(d.bug || {}), ...(d.detail || {}) }
    const payload = collectBugActionPayload(action)
    d.actionDraft = payload
    const validationError = validateBugActionPayload(action, payload, bug)
    if (validationError) {
      d.actionError = validationError
      renderDrawer()
      return
    }
    const message = `确认对禅道 Bug #${bug.id || d.id}「${bug.title || ''}」执行「${meta.label}」？\n\n${describeBugAction(action, payload)}\n\n该操作会立即写入真实禅道。`
    const ok = await afConfirm({ title: meta.title, message, danger: meta.danger, confirmText: `确认${meta.label}`, cancelText: '取消' })
    if (!ok) return
    if (!ZT.drawer || ZT.drawer.id !== d.id) return
    d.busy = true
    d.actionError = ''
    d.notice = ''
    d.action = action
    renderDrawer()
    try {
      const data = await api(`/api/zentao/bugs/${encodeURIComponent(d.id)}/${meta.endpoint}`, {
        method: 'POST',
        body: JSON.stringify(payload),
      })
      if (ZT.drawer && ZT.drawer.id === d.id) {
        if (data?.bug) {
          ZT.drawer.detail = { ...(ZT.drawer.detail || {}), ...data.bug }
          ZT.drawer.bug = { ...(ZT.drawer.bug || {}), ...data.bug }
          if (!ZT.drawer.aiDirty && data.bug.aiDescription !== undefined) {
            ZT.drawer.aiDescription = String(data.bug.aiDescription || '')
          }
          mergeBugIntoList(data.bug)
        }
        ZT.drawer.action = ''
        ZT.drawer.actionDraft = {}
        ZT.drawer.busy = false
        ZT.drawer.actionError = ''
        ZT.drawer.notice = data?.warning || ''
      }
      toast(data?.message || `${meta.label}成功`, data?.warning ? 'warn' : 'ok')
      renderDrawer()
      await fetchBugs()
      ztRender()
    } catch (err) {
      if (ZT.drawer && ZT.drawer.id === d.id) {
        ZT.drawer.busy = false
        ZT.drawer.actionError = err.message || `${meta.label}失败`
        renderDrawer()
      }
      toast(err.message || `${meta.label}失败`, 'err')
    }
  }

  function openBugDrawer(id) {
    const cached = findBug(id)
    ZT.drawer = {
      id: String(id), bug: cached, detail: cached, loading: true, error: '',
      action: '', actionDraft: {}, busy: false, actionError: '', notice: '',
      aiDescription: String(cached?.aiDescription || ''), aiDirty: false, aiBusy: false, aiError: '', aiNotice: '',
    }
    renderDrawer()
    if (!ZT.usersLoaded && !ZT.usersLoading) void fetchUsers()
    api(`/api/zentao/bugs/${encodeURIComponent(id)}`, { silent: true })
      .then((detail) => {
        if (!ZT.drawer || ZT.drawer.id !== String(id)) return
        ZT.drawer.detail = { ...(ZT.drawer.detail || {}), ...detail }
        if (!ZT.drawer.aiDirty && detail && detail.aiDescription !== undefined) {
          ZT.drawer.aiDescription = String(detail.aiDescription || '')
        }
        ZT.drawer.loading = false
        renderDrawer()
      })
      .catch((err) => {
        if (!ZT.drawer || ZT.drawer.id !== String(id)) return
        ZT.drawer.loading = false
        ZT.drawer.error = err.message || '读取 Bug 详情失败'
        renderDrawer()
      })
  }

  async function saveBugAIDescription() {
    const d = ZT.drawer
    if (!d || d.aiBusy) return
    d.aiBusy = true
    d.aiError = ''
    d.aiNotice = ''
    renderDrawer()
    try {
      const data = await api(`/api/zentao/bugs/${encodeURIComponent(d.id)}/ai-description`, {
        method: 'PUT',
        body: JSON.stringify({ aiDescription: String(d.aiDescription || '') }),
      })
      const text = String(data?.aiDescription || '')
      if (ZT.drawer && ZT.drawer.id === d.id) {
        ZT.drawer.aiDescription = text
        ZT.drawer.aiDirty = false
        ZT.drawer.aiBusy = false
        ZT.drawer.aiNotice = text ? 'AI 描述已保存，派发时会优先使用。' : 'AI 描述已清空。'
        ZT.drawer.bug = { ...(ZT.drawer.bug || {}), aiDescription: text }
        ZT.drawer.detail = { ...(ZT.drawer.detail || {}), aiDescription: text }
      }
      mergeBugIntoList({ id: d.id, aiDescription: text })
      toast(text ? 'AI 描述已保存，派发时会优先使用' : 'AI 描述已清空', 'ok')
      renderDrawer()
      ztRender()
    } catch (err) {
      if (ZT.drawer && ZT.drawer.id === d.id) {
        ZT.drawer.aiBusy = false
        ZT.drawer.aiError = err.message || '保存 AI 描述失败'
      }
      renderDrawer()
      toast(err.message || '保存 AI 描述失败', 'err')
    }
  }

  function closeDrawer() {
    if (!ZT.drawer) return
    ZT.drawer = null
    renderDrawer()
  }

  function aiDescriptionSectionHTML(bug) {
    const d = ZT.drawer || {}
    const value = d.aiDescription !== undefined ? d.aiDescription : String(bug.aiDescription || '')
    const saved = String(bug.aiDescription || '').trim()
    const disabled = Boolean(d.aiBusy || d.loading)
    return `<section class="zt-drawer-section zt-ai-section">
      <div class="zt-ai-head">
        <div><h3>AI 修复描述</h3><p>给 AI 改代码看的精简指令，优先于禅道原始 Bug 描述。写清怎么改、改哪些文件/目录和验收点，避免原始描述啰嗦导致改错。</p></div>
        ${saved ? '<span class="hui-badge" data-tone="accent" data-size="sm"><span class="hui-badge-label">已填写</span></span>' : '<span class="hui-badge" data-tone="muted" data-size="sm"><span class="hui-badge-label">未填写</span></span>'}
      </div>
      <textarea data-zt-ai-description rows="6" maxlength="20000" ${disabled ? 'disabled' : ''} placeholder="例如：只改 src/views/order/list.vue 的筛选区和 src/api/order.js；原因：状态枚举已废弃……；不要改其他页面；验收：筛选条件合并查询且删除打印按钮。">${escapeHTML(value)}</textarea>
      <div class="zt-ai-foot">
        <span class="zt-hint">保存在 LoopForge 本地，不改写禅道；派发和定时派活时会优先写入任务说明。Ctrl/⌘ + Enter 保存。</span>
        <button type="button" class="button primary small" data-zt-ai-save ${disabled ? 'disabled' : ''}>${d.aiBusy ? '保存中…' : '保存 AI 描述'}</button>
      </div>
      ${d.aiError ? `<p class="zt-error zt-ai-message">${escapeHTML(d.aiError)}</p>` : ''}
      ${d.aiNotice ? `<p class="zt-success zt-ai-message">${escapeHTML(d.aiNotice)}</p>` : ''}
    </section>`
  }

  function renderDrawer() {
    const existing = document.getElementById('ztBugDrawer')
    if (!ZT.drawer) {
      if (existing) existing.remove()
      return
    }
    const host = existing || document.createElement('div')
    host.id = 'ztBugDrawer'
    if (!existing) document.body.appendChild(host)
    const d = ZT.drawer
    const bug = { ...(d.bug || {}), ...(d.detail || {}) }
    const selected = ZT.selected.has(String(bug.id))
    const assignedDisplay = bug.assignedToName
      ? `${bug.assignedToName}${bug.assignedTo ? `（${bug.assignedTo}）` : ''}`
      : (bug.assignedTo || '未指派')
    const moduleDisplay = bug.moduleTitle || bug.module || '—'
    const productDisplay = bug.productName ? `${bug.productName}（#${bug.productId || '—'}）` : String(bug.productId || '—')
    const metaItems = [
      ['指派给', assignedDisplay],
      ['创建人', bug.openedBy || '—'],
      ['创建时间', bug.openedDate || '—'],
      ['所属模块', moduleDisplay],
      ['所属产品', productDisplay],
      ['Bug 编号', `#${bug.id || d.id}`],
      ['Bug 类型', bugTypeLabel(bug.type)],
      ['确认状态', String(bug.confirmed) === '1' ? '已确认' : '未确认'],
      ['影响版本', bug.openedBuild || '—'],
      ['解决方案', resolutionLabel(bug.resolution)],
      ['解决者', bug.resolvedBy || '—'],
      ['解决时间', bug.resolvedDate || '—'],
      ['解决版本', bug.resolvedBuild || '—'],
      ['关闭者', bug.closedBy || '—'],
      ['关闭时间', bug.closedDate || '—'],
      ['激活次数', bug.activatedCount || '0'],
      ['最后编辑', [bug.lastEditedBy, bug.lastEditedDate].filter(Boolean).join(' · ') || '—'],
    ]
    const files = Array.isArray(bug.files) ? bug.files : []
    const actions = Array.isArray(bug.actions) ? bug.actions : []
    const filesHTML = files.length
      ? `<section class="zt-drawer-section zt-drawer-files">
          <h3>附件（${files.length}）</h3>
          <ul class="zt-file-list">${files.map((file) => `<li>
            <span class="zt-file-name">${escapeHTML(file.title || `文件 #${file.id || ''}`)}</span>
            <span class="zt-file-meta">${escapeHTML([file.extension, formatFileSize(file.size), file.addedBy, file.addedDate].filter(Boolean).join(' · '))}</span>
          </li>`).join('')}</ul>
        </section>`
      : ''
    const actionsHTML = actions.length
      ? `<section class="zt-drawer-section zt-drawer-actions">
          <h3>操作记录（${actions.length}）</h3>
          <ol class="zt-timeline">${actions.slice().reverse().map((item) => `<li>
            <div class="zt-timeline-head"><b>${escapeHTML(actionLabel(item.action))}</b><span>${escapeHTML([item.actor || '系统', item.date || ''].filter(Boolean).join(' · '))}</span></div>
            ${item.comment ? `<p>${escapeHTML(item.comment)}</p>` : ''}
          </li>`).join('')}</ol>
        </section>`
      : ''
    host.innerHTML = `<div class="zt-drawer-backdrop" data-zt-drawer-close></div>
      <aside class="zt-drawer" role="dialog" aria-modal="true" aria-labelledby="ztDrawerTitle">
        <header class="zt-drawer-head">
          <div class="zt-drawer-kicker"><span class="hui-badge" data-tone="muted">禅道 Bug</span><span class="zt-drawer-id">#${escapeHTML(String(bug.id || d.id))}</span></div>
          <button type="button" class="zt-drawer-close" data-zt-drawer-close aria-label="关闭详情">✕</button>
        </header>
        <div class="zt-drawer-body">
          <h2 id="ztDrawerTitle">${escapeHTML(bug.title || 'Bug 详情')}</h2>
          <div class="zt-drawer-badges">
            <span class="hui-badge" data-tone="${bug.severity === '1' ? 'error' : bug.severity === '2' ? 'warn' : 'muted'}" data-size="sm"><span class="hui-badge-label">严重程度 ${escapeHTML(severityLabel(bug.severity))}</span></span>
            <span class="hui-badge" data-tone="muted" data-size="sm"><span class="hui-badge-label">优先级 ${escapeHTML(priorityLabel(bug.priority))}</span></span>
            <span class="hui-badge" data-tone="accent" data-size="sm"><span class="hui-badge-label">${escapeHTML(statusLabel(bug.status))}</span></span>
          </div>
          ${d.loading ? `<p class="zt-drawer-loading">正在从禅道读取完整详情…</p>` : ''}
          ${d.error ? `<p class="zt-drawer-error">读取完整详情失败：${escapeHTML(d.error)}（下方展示列表中的已有信息）</p>` : ''}
          ${aiDescriptionSectionHTML(bug)}
          ${d.loading ? '' : bugActionsHTML(bug)}
          <dl class="zt-drawer-meta">
            ${metaItems.map(([label, value]) => `<div><dt>${escapeHTML(label)}</dt><dd>${escapeHTML(String(value))}</dd></div>`).join('')}
          </dl>
          <section class="zt-drawer-desc">
            <h3>Bug 描述 / 重现步骤</h3>
            <pre>${escapeHTML(bug.description || '（禅道没有返回详细描述）')}</pre>
          </section>
          ${filesHTML}
          ${actionsHTML}
        </div>
        <footer class="zt-drawer-foot">
          ${bug.url ? `<a class="button ghost small" href="${escapeHTML(bug.url)}" target="_blank" rel="noreferrer">在禅道中打开 ↗</a>` : '<span></span>'}
          <button type="button" class="button ${selected ? 'ghost' : 'primary'} small" data-zt-drawer-select="${escapeHTML(String(bug.id || d.id))}">${selected ? '取消勾选' : '勾选此 Bug'}</button>
        </footer>
      </aside>`
    host.querySelectorAll('[data-zt-drawer-close]').forEach((el) => el.addEventListener('click', closeDrawer))
    const selectBtn = host.querySelector('[data-zt-drawer-select]')
    if (selectBtn) {
      selectBtn.addEventListener('click', () => {
        const id = selectBtn.dataset.ztDrawerSelect
        if (ZT.selected.has(id)) ZT.selected.delete(id)
        else ZT.selected.add(id)
        closeDrawer()
        ztRender()
      })
    }
    host.querySelectorAll('[data-zt-action-open]').forEach((el) => el.addEventListener('click', () => {
      if (!ZT.drawer || ZT.drawer.busy) return
      const action = el.dataset.ztActionOpen
      const next = ZT.drawer.action === action ? '' : action
      if (next !== ZT.drawer.action) ZT.drawer.actionDraft = {}
      ZT.drawer.action = next
      ZT.drawer.actionError = ''
      ZT.drawer.notice = ''
      renderDrawer()
    }))
    host.querySelector('[data-zt-action-cancel]')?.addEventListener('click', () => {
      if (!ZT.drawer || ZT.drawer.busy) return
      ZT.drawer.action = ''
      ZT.drawer.actionDraft = {}
      ZT.drawer.actionError = ''
      renderDrawer()
    })
    host.querySelector('[data-zt-action-form]')?.addEventListener('submit', (event) => {
      event.preventDefault()
      if (ZT.drawer?.action) void submitBugAction(ZT.drawer.action)
    })
    host.querySelector('[data-zt-action-submit]')?.addEventListener('click', () => {
      if (ZT.drawer?.action) void submitBugAction(ZT.drawer.action)
    })
    host.querySelector('[data-zt-action-field="resolution"]')?.addEventListener('change', (event) => {
      if (ZT.drawer) ZT.drawer.actionDraft = { ...(ZT.drawer.actionDraft || {}), resolution: event.currentTarget.value }
      const wrap = host.querySelector('[data-zt-duplicate-wrap]')
      if (wrap) wrap.hidden = event.currentTarget.value !== 'duplicate'
    })
    const aiField = host.querySelector('[data-zt-ai-description]')
    aiField?.addEventListener('input', (event) => {
      if (!ZT.drawer) return
      ZT.drawer.aiDescription = event.currentTarget.value
      ZT.drawer.aiDirty = true
      ZT.drawer.aiError = ''
      ZT.drawer.aiNotice = ''
    })
    aiField?.addEventListener('keydown', (event) => {
      if (event.key !== 'Enter' || !(event.ctrlKey || event.metaKey)) return
      event.preventDefault()
      void saveBugAIDescription()
    })
    host.querySelector('[data-zt-ai-save]')?.addEventListener('click', () => { void saveBugAIDescription() })
  }

  /* --------------------------- 从 GitLab 导入项目 --------------------------- */
  function pickGitLabHost(rawUrl) {
    try {
      const u = new URL(String(rawUrl).trim());
      if (!['https:', 'http:'].includes(u.protocol) || !u.host) return ''
      return u.host.toLowerCase()
    } catch (_) { return '' }
  }

  function openImportModal() {
    ensureCatalog().then(() => {
      const pList = projects()
      ZT.importOpen = true
      ZT.importMode = 'create'
      ZT.importEditRepoId = ''
      ZT.importBusy = false
      ZT.importError = ''
      ZT.importForm = {
        projectId: (pList.some((p) => p.id === ZT.projectId) && ZT.projectId) || pList[0]?.id || '',
        repoUrl: '', token: '', defaultBranch: 'main', makeDefault: true,
      }
      renderImportModal()
    })
  }

  function openRepoEditModal() {
    ensureCatalog().then(() => {
      const repo = repositories().find((item) => item.id === ZT.repositoryId)
      if (!repo) { toast('请先选择要重新配置的仓库', 'info'); return }
      const project = projects().find((p) => p.id === repo.projectId)
      ZT.importOpen = true
      ZT.importMode = 'edit'
      ZT.importEditRepoId = repo.id
      ZT.importBusy = false
      ZT.importError = ''
      ZT.importForm = {
        projectId: repo.projectId || ZT.projectId || projects()[0]?.id || '',
        repoUrl: String(globalThis.LoopForgeGitRepositoryReference?.(repo) || repo.webUrl || repo.cloneUrl || ''),
        token: '',
        defaultBranch: repo.defaultBranch || 'main',
        makeDefault: project?.defaultRepositoryId === repo.id,
      }
      renderImportModal()
    })
  }

  async function deleteSelectedRepo() {
    const repo = repositories().find((item) => item.id === ZT.repositoryId)
    if (!repo) { toast('请先选择要删除的仓库', 'info'); return }
    const project = projects().find((p) => p.id === repo.projectId)
    const isDefault = project?.defaultRepositoryId === repo.id
    const message = `确认删除仓库「${repo.name || repo.id}」？删除后无法恢复。${isDefault ? '\n\n它是当前项目的默认仓库，删除后默认仓库会重置为未绑定。' : ''}`
    const ok = typeof afConfirm === 'function'
      ? await afConfirm({ title: '删除仓库', message, danger: true, confirmText: '确认删除', cancelText: '取消' })
      : false
    if (!ok) return
    try {
      await api(`/api/repositories?id=${encodeURIComponent(repo.id)}`, { method: 'DELETE' })
      const list = repositories()
      const idx = list.findIndex((item) => item.id === repo.id)
      if (idx >= 0) list.splice(idx, 1)
      if (project && project.defaultRepositoryId === repo.id) project.defaultRepositoryId = ''
      if (ZT.repositoryId === repo.id) {
        ZT.repositoryId = ''
        ZT.targetBranch = ''
        clearBranches()
        pickDefaults()
      }
      toast(`仓库「${repo.name || repo.id}」已删除`, 'ok')
      ztRender()
      void fetchBranches(true)
    } catch (err) {
      toast(err.message || '删除仓库失败', 'err')
    }
  }

  function closeImportModal() {
    ZT.importOpen = false
    renderImportModal()
  }

  function renderImportModal() {
    const existing = document.getElementById('ztImportModal')
    if (!ZT.importOpen) {
      if (existing) existing.remove()
      return
    }
    let host = existing
    if (!host) {
      host = document.createElement('div')
      host.id = 'ztImportModal'
      document.body.appendChild(host)
    }
    const pList = projects()
    const form = ZT.importForm
    const editing = ZT.importMode === 'edit'
    host.innerHTML = `<div class="zt-modal-backdrop" data-zt-import-close></div>
      <div class="zt-modal-card" role="dialog" aria-modal="true" aria-labelledby="ztImportTitle">
        <header class="zt-modal-head">
          <div><p class="zt-modal-eyebrow">${editing ? '仓库配置' : 'GitLab'}</p><h2 id="ztImportTitle">${editing ? '重新配置仓库' : '导入 GitLab 项目到 LoopForge'}</h2></div>
          <button type="button" class="zt-drawer-close" data-zt-import-close aria-label="关闭">✕</button>
        </header>
        <div class="zt-modal-body">
          ${editing
            ? `<p class="zt-modal-desc">修改仓库地址、默认分支或访问令牌。访问令牌留空表示保持当前已保存的令牌；填写新令牌会覆盖原令牌。</p>`
            : `<p class="zt-modal-desc">粘贴 GitLab 项目地址即可绑定为 LoopForge 仓库（支持嵌套 Group、<code>/-/tree/...</code> 或 <code>/-/merge_requests/...</code> 链接）。私有仓库请同时填写 Personal Access Token，它会保存为当前用户的 GitLab 访问令牌。</p>`}
          <label class="zt-field">目标 LoopForge 项目
            <select data-zt-import-project ${pList.length === 0 ? 'disabled' : ''}>${pList.length === 0 ? '<option value="">暂无项目，请先创建项目</option>' : pList.map((p) => `<option value="${escapeHTML(p.id)}" ${p.id === form.projectId ? 'selected' : ''}>${escapeHTML(p.name || p.id)}</option>`).join('')}</select>
          </label>
          <label class="zt-field">GitLab 项目地址
            <input data-zt-import-url value="${escapeHTML(form.repoUrl)}" placeholder="https://gitlab.com/group/sub/app 或 git@gitlab.com:group/sub/app.git" />
          </label>
          <div class="zt-modal-grid">
            <label class="zt-field">默认分支
              <input data-zt-import-branch value="${escapeHTML(form.defaultBranch)}" placeholder="main" />
            </label>
            <label class="zt-field">${editing ? 'GitLab 访问令牌（留空保持不变）' : 'GitLab 访问令牌（私有仓库填写）'}
              <input data-zt-import-token type="password" autocomplete="off" value="${escapeHTML(form.token)}" placeholder="${editing ? 'glpat-...（填写则覆盖原令牌）' : 'glpat-...'}" />
            </label>
          </div>
          <label class="zt-check"><input type="checkbox" data-zt-import-default ${form.makeDefault ? 'checked' : ''} /><span>设为该项目的默认仓库</span></label>
          ${ZT.importError ? `<p class="zt-error zt-modal-error">${escapeHTML(ZT.importError)}</p>` : ''}
        </div>
        <footer class="zt-modal-foot">
          <button type="button" class="button ghost small" data-zt-import-close>取消</button>
          <button type="button" class="button primary small" data-zt-import-submit ${ZT.importBusy ? 'disabled' : ''}>${ZT.importBusy ? (editing ? '正在保存…' : '正在导入…') : (editing ? '保存仓库配置' : '导入到 LoopForge')}</button>
        </footer>
      </div>`
    const q = (sel) => host.querySelector(sel)
    q('[data-zt-import-project]')?.addEventListener('change', (e) => { ZT.importForm.projectId = e.currentTarget.value })
    q('[data-zt-import-url]')?.addEventListener('input', (e) => { ZT.importForm.repoUrl = e.currentTarget.value; ZT.importError = '' })
    q('[data-zt-import-branch]')?.addEventListener('input', (e) => { ZT.importForm.defaultBranch = e.currentTarget.value })
    q('[data-zt-import-token]')?.addEventListener('input', (e) => { ZT.importForm.token = e.currentTarget.value; ZT.importError = '' })
    q('[data-zt-import-default]')?.addEventListener('change', (e) => { ZT.importForm.makeDefault = e.currentTarget.checked })
    host.querySelectorAll('[data-zt-import-close]').forEach((el) => el.addEventListener('click', closeImportModal))
    q('[data-zt-import-submit]')?.addEventListener('click', submitImport)
  }

  async function submitImport() {
    if (ZT.importBusy) return
    const form = ZT.importForm
    const projectId = form.projectId
    const repoUrl = String(form.repoUrl || '').trim()
    const branch = String(form.defaultBranch || '').trim() || 'main'
    if (!projectId) { ZT.importError = '请选择目标 LoopForge 项目'; renderImportModal(); return }
    if (!repoUrl) { ZT.importError = '请填写 GitLab 项目地址'; renderImportModal(); return }
    const info = typeof parseGongfengRepoURL === 'function' ? parseGongfengRepoURL(repoUrl) : null
    if (!info || !info.cloneUrl) { ZT.importError = '无法识别该 GitLab 项目地址，请填写完整地址（如 https://gitlab.com/group/repo）'; renderImportModal(); return }
    ZT.importBusy = true
    ZT.importError = ''
    renderImportModal()
    try {
      const user = currentUser()
      const token = String(form.token || '').trim()
      const isHTTP = ['http', 'https'].includes(info.provider) && /^https?:\/\//i.test(info.cloneUrl)
      if (isHTTP && token) {
        const host = pickGitLabHost(info.webUrl || info.cloneUrl)
        if (!host) throw new Error('无法从仓库地址解析 GitLab 主机')
        if (!user?.id) throw new Error('当前未登录用户，无法保存 GitLab 访问令牌')
        const creds = await api(`/api/users/${encodeURIComponent(user.id)}/git-http-credentials`, {
          method: 'PUT',
          body: JSON.stringify({ host, name: `${host} GitLab`, platform: 'gitlab', username: 'oauth2', token }),
        })
        if (user) {
          user.gitHttpCredentialsConfigured = Array.isArray(creds) ? creds.length > 0 : true
        }
      }
      const editing = ZT.importMode === 'edit'
      const existing = editing ? (repositories().find((item) => item.id === ZT.importEditRepoId) || {}) : null
      const payload = editing
        ? {
            ...existing,
            id: existing.id || ZT.importEditRepoId,
            projectId,
            provider: info.provider || existing.provider || 'https',
            name: info.name || existing.name || '',
            gongfengProjectId: ['ssh', 'http', 'https'].includes(info.provider) ? '' : (info.project || existing.gongfengProjectId || ''),
            webUrl: info.webUrl || existing.webUrl || '',
            cloneUrl: info.cloneUrl || existing.cloneUrl || '',
            defaultBranch: branch,
            repoUrl,
          }
        : {
            projectId,
            provider: info.provider || 'https',
            name: info.name || '',
            gongfengProjectId: ['ssh', 'http', 'https'].includes(info.provider) ? '' : (info.project || ''),
            webUrl: info.webUrl || '',
            cloneUrl: info.cloneUrl || '',
            defaultBranch: branch,
            repoUrl,
          }
      const repo = await api('/api/repositories', { method: editing ? 'PUT' : 'POST', body: JSON.stringify(payload) })
      const list = hasState() ? (state.data.repositories || (state.data.repositories = [])) : []
      const idx = list.findIndex((item) => item.id === repo.id)
      if (idx >= 0) list[idx] = repo
      else list.push(repo)
      if (hasState()) {
        const project = projects().find((item) => item.id === projectId)
        if (project) {
          const shouldBeDefault = form.makeDefault === true && project.defaultRepositoryId !== repo.id
          const shouldClearDefault = !form.makeDefault && project.defaultRepositoryId === repo.id
          if (shouldBeDefault || shouldClearDefault) {
            const saved = await api('/api/projects', {
              method: 'PUT',
              body: JSON.stringify({ ...project, defaultRepositoryId: shouldBeDefault ? repo.id : '' }),
            })
            if (saved?.id) {
              const pi = projects().findIndex((item) => item.id === saved.id)
              if (pi >= 0) state.data.projects[pi] = saved
            } else {
              project.defaultRepositoryId = shouldBeDefault ? repo.id : ''
            }
          }
        }
      }
      ZT.projectId = projectId
      ZT.repositoryId = repo.id
      ZT.targetBranch = ''
      clearBranches()
      pickDefaults()
      ZT.importBusy = false
      ZT.importOpen = false
      ZT.importMode = 'create'
      ZT.importEditRepoId = ''
      renderImportModal()
      toast(editing
        ? `仓库「${repo.name || repo.id}」已重新配置${token ? '并更新访问令牌' : ''}`
        : (token ? `GitLab 项目「${repo.name}」已导入并保存访问令牌` : `GitLab 项目「${repo.name}」已导入到 LoopForge`), 'ok')
      ztRender()
      void fetchBranches(true)
    } catch (err) {
      ZT.importBusy = false
      ZT.importError = err.message || (ZT.importMode === 'edit' ? '保存仓库配置失败' : '导入 GitLab 项目失败')
      renderImportModal()
    }
  }

  window.loadZentaoView = async function loadZentaoView() {
    const refreshBtn = document.getElementById('ztRefresh')
    if (refreshBtn) { refreshBtn.onclick = () => refreshAll(); wrapButtonLoading(refreshBtn) }
    const toggle = document.getElementById('ztToggleSettings')
    if (toggle) toggle.onclick = () => { ZT.settingsOpen = !ZT.settingsOpen; ztRender() }
    const importBtn = document.getElementById('ztImportGitlab')
    if (importBtn) importBtn.onclick = openImportModal
    if (!ztEscapeBound) {
      ztEscapeBound = true
      document.addEventListener('keydown', (event) => {
        if (event.key !== 'Escape') return
        if (ZT.drawer) closeDrawer()
        else if (ZT.importOpen) closeImportModal()
      })
    }
    // Refresh every time the view is entered so the ZenTao bug list is not
    // stuck on the first snapshot loaded in this browser session.
    await refreshAll()
  }
})();
