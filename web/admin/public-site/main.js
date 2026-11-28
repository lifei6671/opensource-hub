import Alpine from '@alpinejs/csp'
import './style.css'

Alpine.data('siteTheme', () => ({
  theme: 'system',
  init() {
    try { this.theme = localStorage.getItem('site-theme') || 'system' } catch { /* Storage may be disabled. */ }
    this.apply()
    this.firstTheme = window.matchMedia('(prefers-color-scheme: dark)').matches ? 'light' : 'dark'
    const media=window.matchMedia('(prefers-color-scheme: dark)')
    const changed=()=>this.apply()
    media.addEventListener('change',changed)
    this.cleanup=()=>media.removeEventListener('change',changed)
  },
  apply() {
    document.documentElement.classList.toggle('dark',this.theme==='dark'||(this.theme!=='light'&&window.matchMedia('(prefers-color-scheme: dark)').matches))
  },
  nextTheme() {
    return this.theme === 'system' ? this.firstTheme : this.theme === this.firstTheme ? (this.firstTheme === 'dark' ? 'light' : 'dark') : 'system'
  },
  get label() {
    const names = {system:'跟随系统',light:'浅色',dark:'深色'}
    return '外观：' + names[this.theme] + '，切换为' + names[this.nextTheme()]
  },
  toggle() {
    this.theme = this.nextTheme()
    this.change()
  },
  change() {
    try { localStorage.setItem('site-theme',this.theme) } catch { /* Theme still works for this page. */ }
    this.apply()
  },
  destroy(){ this.cleanup?.() },
}))
// Use semantic hidden/fallback markup rather than inline event handlers.
document.addEventListener('error',event=>{
  if(event.target instanceof HTMLImageElement){event.target.classList.add('image-failed')}
},true)
document.querySelectorAll('img').forEach(image=>{
  if(image.complete&&image.naturalWidth===0)image.classList.add('image-failed')
})
Alpine.start()
