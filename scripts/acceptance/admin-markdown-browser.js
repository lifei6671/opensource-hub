// Run with playwright-cli run-code after signing in to the local admin preview.
// App writes are intercepted; preview HTML comes from the real authenticated server.
async page => {
  const assert = (ok, message) => { if (!ok) throw new Error(message) }
  const baseURL = await page.evaluate(() => location.origin)
  const auth = await page.request.get(baseURL + '/api/admin/v1/auth/session')
  assert(auth.ok(), 'Sign in before running the Markdown browser acceptance check')
  const session = (await auth.json()).data
  const errors = [], violations = [], patches = []
  page.on('pageerror', error => errors.push(error.message))
  let record = { id:990901, revision:1, name:'Markdown 验收', name_zh:'', slug:'markdown-acceptance', tagline:'受控编辑器验收', description_md:'## 已有正文\n\n原始 **Markdown**。', kind:'software', website_url:'', license:'MIT', license_url:'', pricing_type:'unknown', featured:false, category_ids:[], tag_ids:[], article_ids:[], aliases:[], platforms:[], media:[], visibility:'draft', approval_state:'pending', created_at:'2026-11-29T00:00:00Z', updated_at:'2026-11-29T00:00:00Z', published_at:null, upstreams:[] }
  let patchGate = null
  async function mockApps(target) {
    await target.route('**/api/admin/v1/apps**', async route => {
      const request = route.request(), path = request.url().split('?')[0].split('/api/admin/v1')[1]
      let response
      if (path === '/apps' && request.method() === 'GET') response = { data:[record], pagination:{ page:1, page_size:24, total:1 } }
      else if (path === '/apps/990901/sync') response = { data:[] }
      else if (path === '/apps/990901' && request.method() === 'GET') response = { data:record }
      else if (path === '/apps/990901' && request.method() === 'PATCH') {
        const payload = request.postDataJSON()
        patches.push(payload)
        if (patchGate) await patchGate
        record = { ...record, ...payload, revision:record.revision + 1 }
        response = { data:record }
      } else throw new Error('Unexpected app write or endpoint: ' + request.method() + ' ' + path)
      await route.fulfill({ status:200, contentType:'application/json', body:JSON.stringify(response) })
    })
  }
  const editorLoads = []
  page.on('request', request => { if (/\/assets\/MarkdownEditor-[^/]+\.js/.test(request.url())) editorLoads.push(request.url()) })
  await mockApps(page)
  await page.goto(baseURL + '/admin/apps')
  await page.getByRole('button', { name:record.name, exact:true }).waitFor()
  assert(editorLoads.length === 0, 'Editing code loaded on the software list')
  await page.getByRole('button', { name:record.name, exact:true }).click()
  await page.getByRole('group', { name:'Markdown 格式' }).waitFor()
  await page.evaluate(() => { window.__markdownCSP = []; document.addEventListener('securitypolicyviolation', event => window.__markdownCSP.push(event.violatedDirective)) })
  const source = page.locator('#app-description')
  assert(await source.inputValue() === record.description_md, 'Existing Markdown changed on load')
  const settled = async text => {
    await page.waitForFunction(text => {
      const preview = document.querySelector('.markdown-live-preview')
      return preview?.getAttribute('aria-busy') === 'false' && preview.textContent.includes(text)
    }, text)
  }
  const markdown = '# 实时预览\n\n中文 **粗体** 与 *斜体*。\n\n- 第一项\n- 第二项\n\n> 引用内容\n\n```js\nconst answer = 42\n```\n\n[项目主页](https://example.com)\n\n<script>window.__markdownXSS = true</script>\n\n![跟踪图片](https://example.invalid/pixel.png)'
  await source.fill(markdown)
  await settled('实时预览')
  assert(patches.length === 0, 'Typing auto-saved the document')
  const expected = await page.request.post(baseURL + '/api/admin/v1/preview', { headers:{ Origin:baseURL, 'X-CSRF-Token':session.csrf_token }, data:{ description_md:markdown } })
  assert(expected.ok(), 'Real server preview failed')
  const expectedHTML = (await expected.json()).data.description_html
  const sameHTML = await page.locator('.markdown-live-preview .prose-preview').evaluate((element, html) => { const expected = document.createElement('div'); expected.innerHTML = html; return element.innerHTML === expected.innerHTML }, expectedHTML)
  assert(sameHTML, 'Live preview diverged from publishing renderer')
  assert(await page.locator('.markdown-live-preview img, .markdown-live-preview script').count() === 0, 'Raw HTML or tracking image rendered')
  assert(!(await page.evaluate(() => window.__markdownXSS)), 'Markdown executed script')
  await source.fill(markdown.split('\n\n<script>')[0])
  await settled('实时预览')
  await source.evaluate(element => { element.scrollTop = 0 })
  await page.evaluate(() => scrollTo(0, 0))
  await page.screenshot({ path:'.local/markdown-editor-qa/editor-desktop.png', fullPage:true })
  await page.locator('.markdown-editor').screenshot({ path:'.local/markdown-editor-qa/editor-control.png' })
  await source.fill('格式文字')
  await source.selectText()
  await page.getByRole('button', { name:'粗体', exact:true }).click()
  assert(await source.inputValue() === '**格式文字**', 'Third-party bold command failed')
  await source.press('Control+z')
  assert(await source.inputValue() === '格式文字', 'Native undo failed')
  await source.press('Control+y')
  assert(await source.inputValue() === '**格式文字**', 'Native redo failed')
  await source.fill('快捷键')
  await source.selectText()
  await source.press('Control+b')
  assert(await source.inputValue() === '**快捷键**', 'Bold keyboard shortcut failed')
  await source.fill('中文输入测试')
  await source.dispatchEvent('keydown', { key:'b', code:'KeyB', ctrlKey:true, isComposing:true })
  assert(await source.inputValue() === '中文输入测试', 'Formatting intercepted IME composition')
  await source.press('Tab')
  assert(!(await source.evaluate(element => element === document.activeElement)), 'Tab trapped keyboard focus')
  const mode = page.getByRole('combobox', { name:'编辑视图' })
  await source.evaluate(element => { element.dataset.qaIdentity = 'retained' })
  await mode.selectOption('preview')
  const nameInput = page.locator('#app-name')
  await nameInput.focus()
  const originalName = await nameInput.inputValue()
  assert(await page.getByRole('button', { name:'粗体', exact:true }).isDisabled(), 'Formatting enabled in preview-only mode')
  // Even a queued source command must not reach a different focused field.
  await source.dispatchEvent('keydown', { key:'b', code:'KeyB', ctrlKey:true })
  assert(await nameInput.inputValue() === originalName && await source.inputValue() === '中文输入测试', 'Preview-only formatting modified another field')
  for (const value of ['edit','live']) await mode.selectOption(value)
  assert(await source.inputValue() === '中文输入测试' && await source.getAttribute('data-qa-identity') === 'retained', 'Mode switch replaced source or textarea')
  let failPreview = true
  await page.route('**/api/admin/v1/preview', async route => {
    if (failPreview) { failPreview = false; await route.fulfill({ status:503, contentType:'application/json', body:JSON.stringify({ error:{ code:'unavailable', message:'预览暂不可用' } }) }) }
    else await route.continue()
  })
  await source.fill('失败后保留正文')
  await page.getByText('预览暂不可用', { exact:true }).waitFor()
  assert(await source.inputValue() === '失败后保留正文', 'Preview failure changed source')
  await page.getByRole('button', { name:'重试预览', exact:true }).click()
  await settled('失败后保留正文')
  await page.unroute('**/api/admin/v1/preview')
  let releaseOld, oldRequested
  const oldGate = new Promise(resolve => { releaseOld = resolve })
  const requested = new Promise(resolve => { oldRequested = resolve })
  await page.route('**/api/admin/v1/preview', async route => {
    if (route.request().postDataJSON().description_md === '旧响应') {
      oldRequested(); await oldGate
      await route.fulfill({ status:200, contentType:'application/json', body:JSON.stringify({ data:{ description_html:'<p>旧响应</p>' } }) }).catch(() => {})
    } else await route.continue()
  })
  await source.fill('旧响应')
  await requested
  await source.fill('最终正文')
  await settled('最终正文')
  releaseOld()
  await page.unroute('**/api/admin/v1/preview')
  assert(await page.locator('.markdown-live-preview .prose-preview').textContent() === '最终正文\n', 'Old response overwrote current preview')
  let releasePatch
  patchGate = new Promise(resolve => { releasePatch = resolve })
  await page.getByRole('button', { name:'保存', exact:true }).click()
  assert(await source.isDisabled() && await mode.isDisabled() && await page.getByRole('button', { name:'粗体', exact:true }).isDisabled(), 'Editor remained writable while saving')
  releasePatch(); patchGate = null
  await page.getByText('已保存', { exact:true }).waitFor()
  assert(record.description_md === '最终正文' && patches.at(-1).description_md === '最终正文', 'Saved Markdown mismatch')
  await page.getByRole('button', { name:'返回软件列表' }).click()
  await page.getByRole('button', { name:record.name, exact:true }).click()
  await page.getByRole('group', { name:'Markdown 格式' }).waitFor()
  assert(await source.inputValue() === '最终正文', 'Saved Markdown did not reload')
  await settled('最终正文')
  const layouts = []
  for (const width of [768,390,320]) {
    await page.setViewportSize({ width, height:844 })
    const layout = await page.evaluate(() => ({ width:innerWidth, scroll:document.documentElement.scrollWidth, button:document.querySelector('.markdown-format-actions button').getBoundingClientRect().height }))
    assert(layout.scroll <= layout.width && layout.button >= 44, 'Mobile Markdown layout or targets failed')
    layouts.push(layout)
  }
  await page.screenshot({ path:'.local/markdown-editor-qa/editor-mobile.png', fullPage:true })
  await page.setViewportSize({ width:1440, height:1000 })
  await page.getByRole('button', { name:'切换深色', exact:true }).click()
  await page.screenshot({ path:'.local/markdown-editor-qa/editor-dark.png', fullPage:true })
  await page.getByRole('button', { name:'切换浅色', exact:true }).click()
  const fallbackPage = await page.context().newPage()
  await mockApps(fallbackPage)
  await fallbackPage.route('**/admin/assets/MarkdownEditor-*.js', route => route.abort('failed'))
  await fallbackPage.goto(baseURL + '/admin/')
  await fallbackPage.getByRole('button', { name:record.name, exact:true }).click()
  await fallbackPage.getByText('编辑器加载失败，可继续编辑 Markdown 源码。', { exact:true }).waitFor()
  await fallbackPage.locator('#app-description').fill('模块失败仍可保存')
  await fallbackPage.getByRole('button', { name:'保存', exact:true }).click()
  await fallbackPage.getByText('已保存', { exact:true }).waitFor()
  assert(record.description_md === '模块失败仍可保存', 'Chunk failure lost editing capability')
  await fallbackPage.close()
  violations.push(...await page.evaluate(() => window.__markdownCSP))
  assert(errors.length === 0 && violations.length === 0, 'Runtime errors or CSP violations')
  return { lazyLoad:true, realServerPreview:true, unsafeHTMLAndImagesOmitted:true, toolbar:true, shortcuts:true, undoRedo:true, compositionGuard:true, tabNavigation:true, modeRetainsSource:true, previewModeReadOnly:true, previewRetry:true, staleResponseIgnored:true, rawMarkdownSaveReload:true, busyReadOnly:true, chunkFailureFallback:true, layouts, pageErrors:errors, cspViolations:violations }
}
