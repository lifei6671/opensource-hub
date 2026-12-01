// Run against the isolated local preview with an authenticated browser.
// All editorial mutations below are intercepted; public pages use the real server.
async browserPage => {
  const page = await browserPage.context().newPage()
  const assert = (value, message) => { if (!value) throw new Error(message) }
  const origin = await browserPage.evaluate(() => location.origin)
  const session = (await (await page.request.get(origin + '/api/admin/v1/auth/session')).json()).data
  const errors = [], writes = [], layouts = []
  page.on('pageerror', error => errors.push(error.message))
  await page.addInitScript(() => {
    window.__designCSP = []
    document.addEventListener('securitypolicyviolation', event => window.__designCSP.push(event.violatedDirective))
  })
  let record = { id:880101, revision:1, name:'设计修复验收', name_zh:'', slug:'design-acceptance', tagline:'设计行为测试', description_md:'已保存正文', kind:'software', website_url:'', license:'MIT', license_url:'', pricing_type:'free', featured:false, category_ids:[1], tag_ids:[], article_ids:[], aliases:[], platforms:['windows','macos'], media:[], visibility:'published', approval_state:'approved', created_at:'2026-12-01T00:00:00Z', updated_at:'2026-12-01T00:00:00Z', published_at:'2026-12-01T00:00:00Z', upstreams:[] }
  const categories = [{id:1,name:'开发工具',slug:'development',revision:1,parent_id:null,sort_order:0}]
  let asset = {id:880103,release_id:880102,revision:1,filename:'design-win.exe',platform:'windows',architecture:'x64',format:'exe',package_type:'installer',recommended:true,visibility:'published',upstream_state:'active'}
  const release = {id:880102,revision:1,tag_name:'v1.0',visibility:'published',sync_complete:true}
  let failTags = false, expirePreview = false, failLogin = false, loginNumber = 0
  let holdTags = true, releaseOldTags, oldTagsStarted = false
  const oldTagsGate = new Promise(resolve => { releaseOldTags = resolve })
  await page.unroute('**/api/admin/v1/**')
  await page.route('**/api/admin/v1/**', async route => {
    const request = route.request(), path = request.url().split('?')[0].split('/api/admin/v1')[1], method = request.method()
    const ok = (data, pagination) => route.fulfill({status:200,contentType:'application/json',body:JSON.stringify({data,...(pagination ? {pagination} : {})})})
    const failure = (status, message) => route.fulfill({status,contentType:'application/json',body:JSON.stringify({error:{message}})})
    if (path === '/auth/session') return ok(session)
    if (path === '/auth/login') {
      if (failLogin) return failure(401, '密码错误')
      loginNumber++
      return ok({...session,csrf_token:'design-reauth-' + loginNumber})
    }
    if (path === '/preview') {
      if (expirePreview) { expirePreview = false; return failure(401, '登录过期') }
      return ok({description_html:'<p>预览</p>'})
    }
    if (path === '/tags' && method === 'GET') {
      if (holdTags) {
        oldTagsStarted = true
        await oldTagsGate
        return failure(401, '旧会话已过期')
      }
      if (failTags) return failure(503, '标签暂不可用')
      return ok([])
    }
    if (method !== 'GET') {
      const payload = request.postDataJSON()
      writes.push({path,method,payload})
      if (path === '/categories') {
        const category = {...payload,id:2,revision:1}
        categories.push(category)
        return ok(category)
      }
      if (path === '/apps/880101') { record = {...record,...payload,revision:record.revision+1}; return ok(record) }
      if (path === '/apps/880101/hide' || path === '/apps/880101/block') {
        record = {...record,visibility:path.endsWith('/block') ? 'blocked' : 'hidden',revision:record.revision+1}
        return ok(record)
      }
      if (path === '/assets/880103') { asset = {...asset,...payload,revision:asset.revision+1}; return ok(asset) }
      if (path === '/releases/880102') { record.revision++; return ok({...release,revision:2}) }
      throw new Error('Unexpected editorial write: ' + path)
    }
    if (path === '/categories') return ok(categories)
    if (path === '/articles') return ok([])
    if (path === '/media') return ok([], {page:1,page_size:24,total:0})
    if (path === '/apps/880101') return ok(record)
    if (path === '/apps') return ok([record], {page:1,page_size:24,total:1})
    if (path === '/apps/880101/sync') return ok([])
    if (path === '/apps/880101/releases') return ok([release], {page:1,page_size:24,total:1})
    if (path === '/releases/880102') return ok(release)
    if (path === '/releases/880102/assets') return ok([asset], {page:1,page_size:24,total:1})
    if (path === '/assets/880103') return ok(asset)
    if (path === '/assets/880103/sources') return ok([])
    if (path === '/download-providers') return ok([])
    if (path === '/system/health') return ok({apps:{published:1,draft:0,blocked:0},schema_version:5,wal_bytes:0,go_heap_bytes:1024,downloads_open:true,operations_state_valid:true,source_health_checks_enabled:false,media:{configured:true,puts:0,errors:0},queue:{pending:0,running:0,retry_wait:0,failed:0}})
    if (path === '/system/backup') return ok({replication:{status:'unknown',values:{}},snapshot:null,restore_check:{last_success_at:'2026-11-30T00:00:00Z',succeeded:false},security_events:{pending:0,unmatched_restrictions:0},replay_complete:true})
    if (path === '/jobs' || path === '/audit-logs') return ok([], {page:1,page_size:24,total:0})
    if (path === '/site-settings') return ok({revision:1,contact_label:'联系管理员',contact_url:'mailto:test@example.com'})
    throw new Error('Unexpected read: ' + path)
  })
  const nav = name => page.getByRole('navigation',{name:'内容管理'}).getByRole('link',{name,exact:true})
  const editor = () => page.getByRole('textbox',{name:'Markdown 正文',exact:true})
  const save = () => page.getByRole('button',{name:'保存并更新',exact:true})
  const openEditor = async () => {
    await page.goto(origin + '/admin/apps/880101/edit')
    await editor().waitFor()
  }
  try {
    await page.setViewportSize({width:1440,height:1000})
    await openEditor()
    await page.waitForFunction(() => document.querySelector('#app-description'))
    assert(oldTagsStarted, 'Delayed old-session request was not started')
    await editor().fill('未保存的正文保留到重新登录后')
    expirePreview = true
    await editor().fill('会话过期仍需保留的最终正文')
    await page.getByRole('heading',{name:'重新登录',exact:true}).waitFor()
    assert(await page.locator('#app-description').inputValue() === '会话过期仍需保留的最终正文', 'Session expiry discarded the editor state')
    assert(!await page.locator('#app-description').isVisible(), 'Expired session left the workspace visible')
    failLogin = true
    await page.getByRole('textbox',{name:'密码',exact:true}).fill('mock-password')
    await page.getByRole('button',{name:'登录',exact:true}).click()
    await page.getByText('密码错误',{exact:true}).waitFor()
    assert(await page.locator('#app-description').inputValue() === '会话过期仍需保留的最终正文', 'Failed reauthentication discarded the editor')
    failLogin = false; holdTags = false
    await page.getByRole('button',{name:'登录',exact:true}).click()
    await editor().waitFor({state:'visible'})
    const oldResponse = page.waitForResponse(response => response.url().endsWith('/tags') && response.status() === 401)
    releaseOldTags()
    await oldResponse
    await page.getByRole('group',{name:'标签',exact:true}).getByRole('textbox').waitFor()
    assert(await editor().inputValue() === '会话过期仍需保留的最终正文', 'Reauthentication did not restore the draft')
    assert(await page.getByRole('heading',{name:'重新登录',exact:true}).count() === 0, 'Delayed old-session 401 invalidated the new session')
    assert(await page.getByText('旧会话已过期',{exact:true}).count() === 0, 'Stale reference error replaced the new result')
    await save().click()
    await page.getByText('已保存',{exact:true}).waitFor()
    assert(record.description_md === '会话过期仍需保留的最终正文', 'Recovered draft was not saved')
    assert(await page.getByRole('button',{name:'发布软件',exact:true}).count() === 0, 'Published editor still offered a contradictory publish step')

    const categoryGroup = page.getByRole('group',{name:'分类',exact:true})
    await categoryGroup.getByRole('button',{name:'新增',exact:true}).click()
    await categoryGroup.getByRole('textbox',{name:'名称',exact:true}).fill('新建资料草稿')
    await nav('标签').click()
    await page.getByRole('alertdialog').waitFor()
    await page.getByRole('button',{name:'继续编辑',exact:true}).click()
    assert(await categoryGroup.getByRole('textbox',{name:'名称',exact:true}).inputValue() === '新建资料草稿', 'Inline reference draft was lost')
    await categoryGroup.getByRole('textbox',{name:'地址标识',exact:true}).fill('inline-category')
    await categoryGroup.getByRole('button',{name:'添加并选中',exact:true}).click()
    await categoryGroup.getByRole('checkbox',{name:'新建资料草稿',exact:true}).waitFor()
    assert(await categoryGroup.getByRole('checkbox',{name:'新建资料草稿',exact:true}).isChecked(), 'Created category was not selected')
    await save().click(); await page.getByText('已保存',{exact:true}).waitFor()
    assert(record.category_ids.includes(2), 'Inline category selection was not saved')

    const tagGroup = page.getByRole('group',{name:'标签',exact:true})
    await tagGroup.getByRole('button',{name:'新增',exact:true}).click()
    await tagGroup.getByRole('textbox',{name:'名称',exact:true}).fill('仅资料草稿')
    await page.getByRole('textbox',{name:'关联 GitHub 仓库',exact:true}).fill('https://github.com/example/repo')
    assert(await page.getByRole('button',{name:'验证并关联',exact:true}).isDisabled(), 'Association could silently accept an incomplete inline draft')
    await page.getByRole('button',{name:'隐藏软件',exact:true}).click()
    await page.getByText('已隐藏',{exact:true}).first().waitFor()
    await nav('标签').click(); await page.getByRole('alertdialog').waitFor()
    await page.getByRole('button',{name:'继续编辑',exact:true}).click()
    assert(await tagGroup.getByRole('textbox',{name:'名称',exact:true}).inputValue() === '仅资料草稿', 'Hiding lost a reference-only draft')
    await nav('标签').click(); await page.getByRole('alertdialog').waitFor()
    await page.getByRole('button',{name:'放弃并离开',exact:true}).click()
    await page.waitForURL(url => url.pathname === '/admin/tags')
    await page.getByRole('heading',{name:'标签',exact:true}).waitFor()
    record.visibility = 'published'
    await openEditor()
    await editor().fill('不能因下架而发布的未保存正文')
    await page.getByRole('button',{name:'安全下架',exact:true}).click()
    await page.getByRole('textbox',{name:'下架原因',exact:true}).fill('测试隔离内容')
    const beforeBlock = writes.length, savedBody = record.description_md
    await page.getByRole('button',{name:'确认下架',exact:true}).click()
    await page.getByText('已下架',{exact:true}).first().waitFor()
    assert(writes.slice(beforeBlock).length === 1 && writes.at(-1).path.endsWith('/block'), 'Blocking saved the dirty public content first')
    assert(record.description_md === savedBody && await editor().inputValue() === '不能因下架而发布的未保存正文', 'Blocking either published or discarded dirty content')
    await nav('标签').click(); await page.getByRole('alertdialog').waitFor(); await page.getByRole('button',{name:'放弃并离开',exact:true}).click()
    await page.waitForURL(url => url.pathname === '/admin/tags')
    await page.getByRole('heading',{name:'标签',exact:true}).waitFor()
    failTags = true
    await page.reload()
    await page.getByText('标签暂不可用',{exact:true}).waitFor()
    assert(await page.getByText('暂无标签',{exact:true}).count() === 0, 'Failed reference load was presented as empty data')
    failTags = false
    await page.getByRole('button',{name:'重新加载标签',exact:true}).click()
    await page.getByText('暂无标签',{exact:true}).waitFor()

    await page.goto(origin + '/admin/sources?app_id=880101')
    await page.waitForURL(url => url.searchParams.get('release_id') === '880102')
    await page.getByRole('button',{name:'设为推荐版本',exact:true}).click()
    await page.getByText('已设为推荐版本',{exact:true}).waitFor()
    const preferred = writes.at(-1)
    assert(preferred.path === '/releases/880102' && preferred.payload.preferred === true && preferred.payload.app_revision > 0, 'Preferred release omitted revision or selection')
    await page.getByRole('button',{name:'design-win.exe',exact:true}).click()
    await page.getByRole('link',{name:'编辑文件分类',exact:true}).click()
    await page.getByRole('combobox',{name:'架构',exact:true}).selectOption('arm64')
    await page.getByRole('button',{name:'保存文件分类',exact:true}).click()
    await page.getByText('文件分类已保存',{exact:true}).waitFor()
    assert(asset.architecture === 'arm64' && writes.at(-1).payload.revision === 1, 'File classification did not use the existing revision contract')
    await page.getByRole('button',{name:'返回来源列表',exact:true}).click()
    await page.getByRole('button',{name:'更换软件',exact:true}).waitFor()
    assert(await page.getByRole('textbox',{name:'查找软件',exact:true}).count() === 0, 'Selected software left the full search list open')
    assert(await page.getByRole('button',{name:'v1.0',exact:true}).count() === 0, 'Selected version left its choices open')
    await page.goto(origin + '/admin/runtime')
    await page.getByText('服务状态',{exact:true}).waitFor()
    const summary = page.locator('section').filter({has:page.getByRole('heading',{name:'服务状态',exact:true})})
    assert((await summary.innerText()).includes('失败'), 'Latest backup failure was hidden behind a historical success')
    assert(!await page.getByText('Go 堆内存',{exact:true}).isVisible(), 'Technical diagnostics remained expanded by default')
    assert(await page.locator('#contact-label').count() === 0, 'Contact settings remained mixed into runtime')
    await nav('站点设置').click(); await page.locator('#contact-label').waitFor()

    record.visibility = 'published'
    await openEditor()
    for (const width of [320,390,768,1440]) {
      await page.setViewportSize({width,height:1000})
      for (const dark of [false,true]) {
        await page.emulateMedia({colorScheme:dark ? 'dark' : 'light'})
        const themeButton = page.getByRole('button',{name:dark ? '切换深色' : '切换浅色',exact:true})
        if (await themeButton.count()) await themeButton.click()
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'Horizontal overflow at ' + width)
        if (width <= 800) {
          assert(await page.getByRole('combobox',{name:'管理模块',exact:true}).inputValue() === 'software', 'Mobile module control lost current section')
          await page.getByRole('link',{name:'发布与分类',exact:true}).click()
          assert(await page.locator('#app-properties').isVisible(), 'Mobile properties jump was missing')
          assert(await page.locator('.editor-header h1').evaluate(element => element.getBoundingClientRect().height < 110), 'Mobile title was squeezed into a narrow column')
        }
        layouts.push({width,dark})
      }
    }
    await page.screenshot({path:'.local/design-fixes-20261201/editor-final.png',fullPage:true})
    const violations = await page.evaluate(() => window.__designCSP)
    assert(violations.length === 0, 'CSP violations: ' + violations.join(', '))
    assert(errors.length === 0, 'Page errors: ' + errors.join(', '))
    return {sessionRecovery:true,failedLoginPreservesDraft:true,delayed401Ignored:true,publishedSaveMeaning:true,inlineReferenceDirtyProtection:true,inlineCreateAndSelect:true,referenceOnlyDraftSurvivesHide:true,blockDoesNotPublishDraft:true,referenceFailureRetry:true,preferredReleaseRevision:true,fileClassification:true,compactSourceContext:true,runtimeFailureVisible:true,settingsSeparated:true,layouts,pageErrors:errors,cspViolations:violations,writes:writes.length}
  } finally {
    releaseOldTags()
    await page.unroute('**/api/admin/v1/**')
    await page.close()
  }
}
