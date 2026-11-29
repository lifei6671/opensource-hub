// playwright-cli run-code --filename scripts/acceptance/admin-router-browser.js
// Requires an authenticated local browser. All editorial writes are intercepted.
async page => {
  const assert = (value, message) => { if (!value) throw new Error(message) }
  const origin = await page.evaluate(()=>location.origin), errors = [], requests = [], writes = []
  const violations=[]
  await page.addInitScript(()=>{window.__routerCSP=[];document.addEventListener('securitypolicyviolation',event=>window.__routerCSP.push(event.violatedDirective))})
  page.on('pageerror', e => errors.push(e.message))
  const record = { id:990902, revision:1, name:'路由验收', name_zh:'', slug:'router-acceptance', tagline:'路由测试', description_md:'原始正文', kind:'software', website_url:'', license:'MIT', license_url:'', pricing_type:'unknown', featured:false, category_ids:[], tag_ids:[], article_ids:[], aliases:[], platforms:[], media:[], visibility:'draft', approval_state:'pending', created_at:'2026-11-29T00:00:00Z', updated_at:'2026-11-29T00:00:00Z', published_at:null, upstreams:[] }
  const records = new Map([[record.id,record]])
  const taxon = {id:990903,name:'测试分类',slug:'router-category',revision:1,parent_id:null,sort_order:0}
  const group = {id:990904,title:'测试合集',name:'测试替代',slug:'router-group',description:'',visibility:'draft',revision:1,members:[]}
  const provider = {id:990905,revision:1,name:'测试提供者',type:'mirror',host:'example.com',priority:100,enabled:false,approval_state:'pending',authorization_note:'',health_status:'unknown',url_template:''}
  const source = {id:990906,asset_id:990907,provider_id:provider.id,revision:1,url:'https://example.com/file.zip',enabled:false,approval_state:'pending',health_status:'unknown',health_failures:0}
  let releaseWrite = null, writeGate = null, failWrite = false, writeStarted = false
  await page.unroute('**/api/admin/v1/**')
  await page.route('**/api/admin/v1/**', async route => {
    const request=route.request(), search=request.url().split('?')[1]??'', path=request.url().split('?')[0].split('/api/admin/v1')[1], method=request.method()
    requests.push({path,search:search,method})
    let data, pagination
    if (path.startsWith('/auth/') || path==='/preview') return route.continue()
    if (method!=='GET') {
      writes.push({path,method,payload:request.postDataJSON()});writeStarted=true
      if(writeGate)await writeGate
      if(failWrite)return route.fulfill({status:409,contentType:'application/json',body:JSON.stringify({error:{code:'conflict',message:'保存冲突'}})})
      const payload=request.postDataJSON()
      if(path==='/apps/import')data={...record,import_suggestions:{category_ids:[taxon.id],tag_ids:[],platforms:[],evidence:[],warnings:[]}}
      else if(path==='/apps' || /^\/apps\/\d+$/.test(path)) {const id=path==='/apps'?990908:Number(path.split('/')[2]);data={...record,...records.get(id),...payload,id,revision:2};records.set(id,data)}
      else if(path.startsWith('/categories')) {Object.assign(taxon,payload);data=taxon}
      else if(path.startsWith('/collections'))data={...group,...payload}
      else if(path.startsWith('/download-providers'))data={...provider,...payload}
      else if(path.startsWith('/sources') || /\/sources$/.test(path))data={...source,...payload}
      else throw new Error('Unexpected write '+method+' '+path)
    } else if(path==='/apps') {data=[record];pagination={page:Number(search.match(/(?:^|&)page=(\d+)/)?.[1]??1),page_size:24,total:80}}
    else if(/^\/apps\/\d+$/.test(path)){data=records.get(Number(path.split('/')[2]));if(!data)return route.fulfill({status:404,contentType:'application/json',body:JSON.stringify({error:{message:'软件不存在'}})})}
    else if(/\/apps\/\d+\/sync$/.test(path))data=[]
    else if(path==='/categories')data=[taxon]
    else if(path==='/tags' || path==='/articles')data=[]
    else if(path==='/collections' || path==='/alternatives'){data=[group];pagination={page:1,page_size:24,total:80}}
    else if(/^\/(collections|alternatives)\/\d+$/.test(path))data=path.startsWith('/alternatives')?{...group,title:undefined}:group
    else if(/\/apps\/\d+\/releases$/.test(path)){data=[{id:990909,tag_name:'v1.0'}];pagination={page:1,page_size:24,total:80}}
    else if(path==='/releases/990909/assets'){data=[{id:source.asset_id,filename:'router-file.zip'}];pagination={page:1,page_size:24,total:80}}
    else if(path==='/jobs'||path==='/audit-logs'||path==='/media'){data=[];pagination={page:1,page_size:24,total:80}}
    else if(path==='/site-settings')data={revision:1,contact_label:'联系管理员',contact_url:'https://example.com/contact'}
    else if(path==='/download-providers')data=[provider]
    else if(path===`/assets/${source.asset_id}`)data={id:source.asset_id,filename:'router-file.zip'}
    else if(path===`/assets/${source.asset_id}/sources`)data=[source]
    else if(path==='/stats')data={from:'2026-11-01',to:'2026-11-20',page_views:1,download_clicks:1,days:[],apps:[],sources:[]}
    else if(path==='/media'){data=[];pagination={page:1,page_size:24,total:80}}
    else return route.continue()
    await route.fulfill({status:200,contentType:'application/json',body:JSON.stringify({data,...(pagination?{pagination}:{})})})
  })
  const go=async path=>{await page.goto(origin+path);await page.getByRole('navigation').waitFor()}
  const at=async path=>{await page.waitForURL(url=>url.pathname===path);await page.waitForFunction(path=>document.querySelector('nav [aria-current=page]')?.getAttribute('href')===('/admin/'+path.split('/')[2]),path)}
  const nav=label=>page.getByRole('navigation').getByRole('link',{name:label,exact:true})
  const dialog=()=>page.getByRole('alertdialog')
  const discard=async()=>{await dialog().getByRole('button',{name:'放弃并离开'}).click();await dialog().waitFor({state:'hidden'})}
  await go('/admin/')
  await at('/admin/apps')
  await page.getByRole('button',{name:record.name,exact:true}).waitFor()
  await page.waitForFunction(()=>document.querySelector('.table-wrap')?.getAttribute('aria-busy')==='false')
  const beforeHistory=await page.evaluate(()=>history.length)
  await page.getByRole('textbox',{name:'搜索软件',exact:true}).fill('中文 editor')
  await page.waitForURL(url=>url.searchParams.get('q')==='中文 editor')
  assert(await page.evaluate(()=>history.length)===beforeHistory,'Search typing created history entries')
  await page.getByRole('combobox',{name:'公开状态'}).selectOption('draft')
  await page.getByRole('button',{name:'下一页',exact:true}).click()
  await page.waitForURL(url=>url.searchParams.get('page')==='2')
  const listURL=page.url()
  await page.reload()
  await page.getByRole('button',{name:record.name,exact:true}).waitFor()
  assert(await page.getByRole('textbox',{name:'搜索软件',exact:true}).inputValue()==='中文 editor','Search did not restore')
  assert(await page.getByRole('combobox',{name:'公开状态'}).inputValue()==='draft','Filter did not restore')
  await page.goBack();await page.waitForURL(url=>!url.searchParams.has('page'))
  await page.goForward();await page.waitForURL(url=>url.searchParams.get('page')==='2')
  await page.getByRole('button',{name:record.name,exact:true}).click();await at(`/admin/apps/${record.id}/edit`)
  await page.locator('#app-name').waitFor()
  assert(page.url().split('?')[1]===listURL.split('?')[1],'Edit lost list query')
  await page.reload();await page.locator('#app-name').waitFor()
  assert(await page.locator('#app-name').inputValue()===record.name,'Direct edit reload failed')
  await page.locator('#app-name').fill('未保存名称')
  await nav('分类').click();await dialog().waitFor()
  await dialog().getByRole('button',{name:'继续编辑'}).click()
  assert(await page.locator('#app-name').inputValue()==='未保存名称','Cancel lost edited content')
  // POP navigation must be reversible when the user cancels.
  await page.evaluate(()=>history.back());await dialog().waitFor()
  await dialog().getByRole('button',{name:'继续编辑'}).click()
  assert(page.url().split('?')[0].endsWith(`/${record.id}/edit`),'Cancel back left the editor')
  violations.push(...await page.evaluate(()=>window.__routerCSP))
  assert(await page.evaluate(()=>{const e=new Event('beforeunload',{cancelable:true});window.dispatchEvent(e);return e.defaultPrevented}),'Reload was not protected')
  await page.getByRole('button',{name:'返回软件列表'}).click();await dialog().waitFor();await discard()
  assert(page.url()===listURL,'Return did not restore list URL')
  await page.goForward().catch(()=>{})
  // Open and navigate within the SPA to exercise a blocked forward operation.
  await page.getByRole('button',{name:record.name,exact:true}).click();await page.locator('#app-name').waitFor()
  await nav('分类').click();await at('/admin/categories')
  await page.goBack();await page.locator('#app-name').waitFor()
  await page.evaluate(()=>window.__routerStage='forward-guard')
  await page.locator('#app-name').fill('前进保护')
  await page.evaluate(()=>history.forward());await dialog().waitFor();await discard();await at('/admin/categories')
  // Every module has its own link and URL.
  for(const [label,path] of [['标签','tags'],['文章','articles'],['图片','media'],['合集','collections'],['替代方案','alternatives'],['统计','statistics'],['下载来源','sources'],['运行状态','runtime']]){
    assert(await nav(label).getAttribute('href')===`/admin/${path}`,'Sidebar href missing')
    await nav(label).click();await at(`/admin/${path}`)
  }
  for(const [path,selector,value] of [['categories/990903/edit','#metadata-name',taxon.name],['collections/990904/edit','#group-name',group.title],['alternatives/990904/edit','#group-name',group.name],['sources/providers/990905/edit','#provider-name',provider.name],['sources/assets/990907/sources/990906/edit','#source-provider',String(provider.id)]]){
    await go('/admin/'+path);await page.locator(selector).waitFor();assert(await page.locator(selector).inputValue()===value,'Direct route loaded wrong record '+path)
    await page.reload();await page.locator(selector).waitFor()
  }
  await page.getByRole('button',{name:'返回来源列表'}).click();await at('/admin/sources')
  assert(page.url().includes('asset_id='+source.asset_id),'Direct source return lost file')
  await page.getByText('router-file.zip',{exact:true}).waitFor()
  // New software adopts its ID, never POSTs twice after refresh.
  await go('/admin/apps/new')
  await page.locator('#app-name').fill('新建软件验收');await page.locator('#app-slug').fill('new-router-app')
  await page.getByRole('button',{name:'保存',exact:true}).click();await at('/admin/apps/990908/edit')
  await page.reload();await page.locator('#app-name').waitFor()
  assert(await page.locator('#app-name').inputValue()==='新建软件验收','Created software URL reload failed')
  // Back while saving waits for the write and honors the requested destination.
  await page.evaluate(()=>window.__routerStage='pending-save')
  await go('/admin/categories');await page.getByRole('button',{name:'新增分类'}).click();await at('/admin/categories/new')
  await page.locator('#metadata-name').fill('新分类');await page.locator('#metadata-slug').fill('new-category')
  writeStarted=false;writeGate=new Promise(resolve=>releaseWrite=resolve)
  await page.getByRole('button',{name:'保存',exact:true}).click()
  await page.waitForFunction(()=>document.querySelector('.metadata-form fieldset')?.disabled)
  await page.evaluate(()=>history.back())
  assert(await dialog().count()===0,'Pending write offered discard')
  assert(writeStarted,'Save request was not sent')
  releaseWrite();writeGate=null
  await at('/admin/categories');assert(!page.url().split('?')[0].endsWith('/edit'),'Create redirect defeated back')
  // A failed write keeps the draft and asks before completing the pending back.
  await page.getByRole('button',{name:'新增分类'}).click();await page.locator('#metadata-name').fill('冲突草稿');await page.locator('#metadata-slug').fill('conflict')
  await page.evaluate(()=>window.__routerStage='failed-save')
  failWrite=true;writeGate=new Promise(resolve=>releaseWrite=resolve)
  await page.getByRole('button',{name:'保存',exact:true}).click();await page.evaluate(()=>history.back());releaseWrite();writeGate=null
  await dialog().waitFor();await dialog().getByRole('button',{name:'继续编辑'}).click()
  assert(await page.locator('#metadata-name').inputValue()==='冲突草稿','Failed write lost draft')
  failWrite=false
  await nav('软件').click();await discard()
  // Invalid routes/IDs must never turn into a blank create form.
  for(const path of ['apps/nope/edit','apps/999999/edit','categories/999999/edit','sources/nope','unknown']){
    await go('/admin/'+path)
    await page.waitForFunction(()=>document.querySelector('main')?.textContent.match(/页面不存在|软件不存在|条目不存在/))
    assert(await page.locator('#app-name,#metadata-name,#provider-name').count()===0,'Invalid route rendered create form '+path)
  }
  await go('/admin/statistics?from=2026-11-01&to=2026-11-20&app_id=990902')
  assert(await page.locator('#stats-from').inputValue()==='2026-11-01','Stats URL dates lost')
  await go('/admin/collections?page=2&app_q=hello&app_page=3')
  await page.getByRole('button',{name:group.title,exact:true}).waitFor()
  assert(requests.some(r=>r.path==='/collections'&&r.search.includes('page=2')),'Collection URL page not used')
  assert(requests.some(r=>r.path==='/apps'&&decodeURIComponent(r.search.replaceAll('+',' ')).includes('q=中文 editor')&&r.search.includes('page=2')),'List URL parameters not sent')
  await go('/admin/runtime?jobs_page=2&audit_page=3')
  await page.locator('#contact-label').waitFor()
  await page.locator('#contact-label').fill('尚未保存的联系信息')
  const jobsSection=page.locator('section').filter({has:page.getByRole('heading',{name:'同步任务',exact:true})})
  await jobsSection.getByRole('button',{name:'下一页',exact:true}).click()
  await page.waitForURL(u=>u.searchParams.get('jobs_page')==='3')
  assert(await page.locator('#contact-label').inputValue()==='尚未保存的联系信息'&&await dialog().count()===0,'Pagination discarded a live form')
  assert(requests.some(r=>r.path==='/audit-logs'&&r.search.includes('page=3')),'Audit pagination not restored')
  await nav('下载来源').click();await discard()
  await go('/admin/sources?app_id=990902&release_id=990909&asset_id=990907&releases_page=2&files_page=3&app_q=keyword&app_page=2')
  await page.getByText('router-file.zip',{exact:true}).first().waitFor()
  await page.locator('details.ops-section > summary').click()
  await page.getByRole('textbox',{name:'查找软件',exact:true}).waitFor()
  assert(await page.getByRole('textbox',{name:'查找软件',exact:true}).inputValue()==='keyword','Picker query not restored')
  assert(requests.some(r=>r.path==='/apps/990902/releases'&&r.search.includes('page=2'))&&requests.some(r=>r.path==='/releases/990909/assets'&&r.search.includes('page=3')),'File picker pages not restored')
  await go('/admin/apps/990902/edit?media_page=2')
  await page.getByText('从图片库选择',{exact:true}).click()
  await page.locator('.media-library').waitFor()
  assert(requests.some(r=>r.path==='/media'&&r.search.includes('page=2')),'Media picker page not restored')
  await go('/admin/apps')
  await page.locator('#repository').fill('https://github.com/example/router-acceptance')
  await page.getByRole('button',{name:'收录',exact:true}).click()
  await at('/admin/apps/990902/edit')
  await page.getByText(/已生成收录建议/).waitFor()
  assert(await page.getByRole('checkbox',{name:taxon.name,exact:true}).isChecked(),'Import suggestions lost during routing')
  assert(await page.evaluate(()=>history.state.usr===null),'Transient import state retained in history')
  await page.getByRole('button',{name:'保存',exact:true}).click();await page.getByText('已保存',{exact:true}).waitFor()
  await page.goBack();await at('/admin/apps')
  await page.goForward();await at('/admin/apps/990902/edit');await page.locator('#app-name').waitFor()
  assert(await page.getByText(/已生成收录建议/).count()===0,'Saved import suggestions re-applied on forward')
  const authResponse=await page.request.get(origin+'/api/admin/v1/auth/session'), session=(await authResponse.json()).data
  const loginPage=await page.context().newPage();let loggedIn=false
  await loginPage.route('**/api/admin/v1/**',async route=>{
    const path=route.request().url().split('?')[0].split('/api/admin/v1')[1]
    if(path==='/auth/session')return route.fulfill({status:loggedIn?200:401,contentType:'application/json',body:JSON.stringify(loggedIn?{data:session}:{error:{message:'需要登录'}})})
    if(path==='/auth/login'){loggedIn=true;return route.fulfill({status:200,contentType:'application/json',body:JSON.stringify({data:session})})}
    if(path==='/apps/990902')return route.fulfill({contentType:'application/json',body:JSON.stringify({data:record})})
    if(path==='/apps/990902/sync')return route.fulfill({contentType:'application/json',body:JSON.stringify({data:[]})})
    return route.continue()
  })
  await loginPage.goto(origin+'/admin/apps/990902/edit?q=restore&page=2')
  await loginPage.getByRole('textbox',{name:'密码',exact:true}).fill('mock-login-only')
  await loginPage.getByRole('button',{name:'登录',exact:true}).click();await loginPage.locator('#app-name').waitFor()
  assert(loginPage.url().endsWith('/admin/apps/990902/edit?q=restore&page=2'),'Login lost requested deep URL')
  await loginPage.close()
  await go('/admin/collections?page=2')
  await page.screenshot({path:'.local/admin-router-qa/list.png',fullPage:true})
  await page.unroute('**/api/admin/v1/**')
  violations.push(...await page.evaluate(()=>window.__routerCSP));assert(violations.length===0,'CSP violations: '+violations.join('; '))
  assert(errors.length===0,'Runtime errors: '+errors.join('; '))
  return {loginRetainsURL:true,importStateConsumed:true,moduleURLs:true,searchFilterPagination:true,refreshDirectEdit:true,historyBackForward:true,listContext:true,dirtyCancelDiscard:true,reloadGuard:true,newRecordCanonicalURL:true,pendingSaveBack:true,failedSaveBack:true,sourceFileContext:true,invalidRoutes:true,statsURL:true,namespacedPagination:true,paginationPreservesDraft:true,pageErrors:errors,cspViolations:violations,writes:writes.length}
}
