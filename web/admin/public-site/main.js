import Alpine from '@alpinejs/csp'
import './style.css'

Alpine.data('siteTheme', () => ({
  theme: 'system',
  init() {
    try { this.theme = localStorage.getItem('site-theme') || 'system' } catch { /* Storage may be disabled. */ }
    this.apply()
    const media=window.matchMedia('(prefers-color-scheme: dark)')
    const changed=()=>this.apply()
    media.addEventListener('change',changed)
    this.cleanup=()=>media.removeEventListener('change',changed)
  },
  apply() {
    document.documentElement.classList.toggle('dark',this.theme==='dark'||(this.theme!=='light'&&window.matchMedia('(prefers-color-scheme: dark)').matches))
  },
  change() {
    try { localStorage.setItem('site-theme',this.theme) } catch { /* Theme still works for this page. */ }
    this.apply()
  },
  destroy(){ this.cleanup?.() },
}))
Alpine.data('assetFilter',()=>({
  init(){
    if(new URLSearchParams(location.search).has('platform'))return
    const ua=navigator.userAgent
    this.detected=/Android/i.test(ua)?'android':/iPhone|iPad/i.test(ua)?'ios':/Windows/i.test(ua)?'windows':/Mac/i.test(ua)?'macos':/Linux/i.test(ua)?'linux':''
    const button=this.$root.querySelector('[data-system]')
    if(this.detected&&button){button.hidden=false;button.textContent='仅看 '+({windows:'Windows',macos:'macOS',linux:'Linux',android:'Android',ios:'iOS'}[this.detected])}
  },
  currentSystem(){const input=this.$root.querySelector('[name=platform]');input.value=this.detected;this.$root.requestSubmit()},
}))
// Use semantic hidden/fallback markup rather than inline event handlers.
document.addEventListener('error',event=>{
  if(event.target instanceof HTMLImageElement){event.target.classList.add('image-failed')}
},true)
document.querySelectorAll('img').forEach(image=>{
  if(image.complete&&image.naturalWidth===0)image.classList.add('image-failed')
})
Alpine.start()
