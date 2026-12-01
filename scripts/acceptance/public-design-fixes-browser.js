// Requires the retained isolated preview catalog containing Prism releases.
// Exercises real SSR navigation without following an external download.
async browserPage => {
  const page = await browserPage.context().newPage()
  const origin = await browserPage.evaluate(() => location.origin)
  const assert = (value, message) => { if (!value) throw new Error(message) }
  const errors = [], layouts = []
  page.on('pageerror', error => errors.push(error.message))
  await page.addInitScript(() => {
    window.__publicDesignCSP = []
    document.addEventListener('securitypolicyviolation', event => window.__publicDesignCSP.push(event.violatedDirective))
  })
  try {
    await page.setViewportSize({width:1440,height:1000})
    await page.goto(origin + '/apps?q=prism&platform=macos')
    await page.getByRole('link',{name:'prism-download-manager',exact:true}).click()
    assert(await page.evaluate(() => new URL(location.href).searchParams.get('platform')) === 'macos', 'Catalog platform did not reach detail')
    assert(await page.getByRole('combobox',{name:'下载平台',exact:true}).inputValue() === 'macos', 'Download platform selector did not restore')
    assert(await page.getByRole('link',{name:/官方下载 Windows/}).count() === 0, 'Selected macOS page offered Windows primary download')
    assert(await page.locator('.filename').filter({hasText:'windows'}).count() === 0, 'Download list ignored the selected platform')
    await page.getByRole('combobox',{name:'芯片架构',exact:true}).selectOption('x64')
    await page.getByRole('button',{name:'选择',exact:true}).click()
    const primary = page.getByRole('link',{name:'官方下载 macOS x64',exact:true})
    await primary.waitFor()
    assert((await primary.getAttribute('href')).startsWith('/download/'), 'Explicit Intel choice lost its eligible download')
    assert((await page.locator('.download-caption').innerText()).includes('x64'), 'Primary chip identity is not visible')
    assert(await page.locator('.filename').filter({hasText:'aarch64'}).count() === 0, 'Intel filter included Apple Silicon file')
    await page.screenshot({path:'.local/design-fixes-20261201/download-selection.png',fullPage:true})
    await page.getByRole('combobox',{name:'下载平台',exact:true}).selectOption('')
    await page.getByRole('combobox',{name:'芯片架构',exact:true}).selectOption('')
    await page.getByRole('button',{name:'选择',exact:true}).click()
    const extras = page.locator('details.other-files')
    assert(!await extras.getByText('latest.json',{exact:true}).isVisible(), 'Auxiliary updater config was initially expanded')
    await extras.locator('summary').first().click()
    assert(await extras.getByText('latest.json',{exact:true}).isVisible(), 'Other files became inaccessible')
    await page.getByRole('combobox',{name:'下载平台',exact:true}).selectOption('macos')
    await page.getByRole('combobox',{name:'芯片架构',exact:true}).selectOption('x64')
    await page.getByRole('button',{name:'选择',exact:true}).click()
    await primary.waitFor()
    await page.getByRole('link',{name:'历史版本',exact:true}).click()
    assert(await page.getByRole('link',{name:/v1\.2\.10/}).first().getAttribute('href').then(href => href.includes('architecture=x64') && href.includes('platform=macos')), 'History release row lost explicit platform or chip')
    const preferredLink = page.getByRole('link',{name:'查看推荐版本',exact:true})
    assert((await preferredLink.getAttribute('href')).endsWith('#downloads'), 'History page lost its recommended-version target')
    await page.goto(origin + '/')
    const hrefs = await page.locator('.app-card h3 a').evaluateAll(links => links.map(link => link.getAttribute('href')))
    assert(hrefs.length === new Set(hrefs).size, 'Homepage repeats a software card')
    assert(await page.getByRole('heading',{name:'热门软件',exact:true}).count() === 0, 'Editorial selection is still labeled popular')
    const zeroCategories = await page.locator('.category-count').allTextContents()
    assert(zeroCategories.every(count => Number(count) > 0), 'Homepage still lists empty categories')
    for (const width of [320,390,768,1440]) {
      await page.setViewportSize({width,height:1000})
      for (const dark of [false,true]) {
        for (let attempt=0; attempt<3; attempt++) {
          if (await page.evaluate(() => document.documentElement.classList.contains('dark')) === dark) break
          await page.getByRole('button',{name:/外观：/}).click()
        }
        assert(await page.evaluate(() => document.documentElement.classList.contains('dark')) === dark, 'Theme did not change')
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'Homepage overflow at ' + width)
        layouts.push({width,dark})
      }
    }
    await page.screenshot({path:'.local/design-fixes-20261201/home-final.png',fullPage:true})
    const violations = await page.evaluate(() => window.__publicDesignCSP)
    assert(errors.length === 0 && violations.length === 0, 'Runtime or CSP errors in the real public flow')
    return {realSSR:true,platformCarried:true,explicitChipDownload:true,auxiliaryFilesCollapsed:true,historyTarget:true,uniqueHomepageCards:true,emptyCategoriesHidden:true,layouts,pageErrors:errors,cspViolations:violations}
  } finally { await page.close() }
}
