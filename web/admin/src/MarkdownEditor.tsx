import { useRef, useState } from 'react'
import { Heading2, Bold, Italic, Quote, Link, CodeXml, List, ListOrdered, Minus } from 'lucide-react'
import { heading2, bold, italic, quote, link, codeBlock, unorderedListCommand, orderedListCommand, hr, TextAreaCommandOrchestrator } from '@uiw/react-md-editor/commands'
import type { ICommand } from '@uiw/react-md-editor/commands'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { MarkdownPreview } from './MarkdownPreview'
import type { MarkdownEditorProps } from './MarkdownField'

const toolbar = [
  { command:heading2, title:'二级标题', icon:Heading2 }, { command:bold, title:'粗体', icon:Bold },
  { command:italic, title:'斜体', icon:Italic }, { command:quote, title:'引用', icon:Quote },
  { command:link, title:'链接', icon:Link }, { command:codeBlock, title:'代码块', icon:CodeXml },
  { command:unorderedListCommand, title:'无序列表', icon:List }, { command:orderedListCommand, title:'有序列表', icon:ListOrdered },
  { command:hr, title:'分隔线', icon:Minus },
]
type Mode = 'edit' | 'live' | 'preview'

export default function MarkdownEditor({ value, disabled, onChange }:MarkdownEditorProps) {
  const input = useRef<HTMLTextAreaElement>(null)
  const [mode, setMode] = useState<Mode>('live')
  function execute(command:ICommand) {
    if (disabled || mode === 'preview' || !input.current) return
    new TextAreaCommandOrchestrator(input.current).executeCommand(command)
    onChange(input.current.value)
  }
  return <div className="markdown-editor" data-mode={mode}>
    <div className="markdown-toolbar">
      <div className="markdown-format-actions" role="group" aria-label="Markdown 格式">{toolbar.map(({ command, title, icon:Icon }) => <Button key={title} type="button" variant="ghost" size="icon" aria-label={title} title={title} disabled={disabled || mode === 'preview'} onMouseDown={event => event.preventDefault()} onClick={() => execute(command)}><Icon /></Button>)}</div>
      <NativeSelect aria-label="编辑视图" value={mode} disabled={disabled} onChange={event => setMode(event.target.value as Mode)}><NativeSelectOption value="edit">仅编辑</NativeSelectOption><NativeSelectOption value="live">边写边预览</NativeSelectOption><NativeSelectOption value="preview">仅预览</NativeSelectOption></NativeSelect>
    </div>
    <div className="markdown-panes">
      <div className="markdown-source" hidden={mode === 'preview'}><Textarea ref={input} id="app-description" aria-label="Markdown 正文" className="markdown-input" value={value} disabled={disabled} maxLength={200000} spellCheck={false} placeholder="使用 Markdown 介绍软件的用途、功能与适用人群。" onChange={event => onChange(event.target.value)} onKeyDown={event => {
        if (disabled || event.nativeEvent.isComposing) return
        if ((event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey) {
          const command = event.key.toLowerCase() === 'b' ? bold : event.key.toLowerCase() === 'i' ? italic : null
          if (command) { event.preventDefault(); execute(command) }
        }
      }} /></div>
      {mode !== 'edit' ? <MarkdownPreview value={value} /> : null}
    </div>
  </div>
}
