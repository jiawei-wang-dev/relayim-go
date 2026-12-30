// RelayIM bindings for CollectUI Arc and Arc Pro. The existing draft,
// account, overlay lifecycle and transport stay in app.js.
import {useState} from 'react'
import {X} from 'lucide-react'
import SegmentedControl from './arc/segmented-control/segmented-control'
import EmojiPicker from './arc/emoji-picker/emoji-picker'
import {AvatarGroup} from './arc/avatar-group/avatar-group'
import {SearchField} from './arc/search-field/search-field'

import {ArcProvider,ArcImg,type ArcImageProps} from './arc/lib/arc-provider'
import type {AvatarGroupMember} from './arc/avatar-group/avatar-group'

// ArcProvider's image slot maps an existing demo portrait tile to a local
// image. Authenticated roster entries have no demo source and use initials.
function Portrait({src,...props}:ArcImageProps){
  const face=src.match(/^\/portraits\.jpg#face-([0-8])$/)
  if(!face)return <ArcImg {...props} src={src}/>
  const i=Number(face[1])
  return <span className="portrait-crop">
    <ArcImg {...props} src="/portraits.jpg" loading="eager"
      style={{transform:'scale(3.06)',transformOrigin:(i%3*50)+'% '+(Math.floor(i/3)*50)+'%',borderRadius:0}} />
  </span>
}
export function Participants({members}:{members:AvatarGroupMember[]}){
  return <ArcProvider image={Portrait}>
    <AvatarGroup size="sm" max={3} label="群成员" members={members}/>
  </ArcProvider>
}

export function ConversationSearch({value,onQuery}:{value:string,onQuery:(s:string)=>void}){
  return <div className="arc-filter">
    <SearchField id="filter" label="搜索会话" aria-label="搜索会话" placeholder="搜索会话"
      aria-controls="threads" aria-keyshortcuts="Meta+K Control+K" enterKeyHint="go" autoComplete="off"
      title="方向键选择，回车打开，Esc 清空" value={value} onValueChange={onQuery}/>
    {!value && <kbd aria-hidden="true">{navigator.platform.startsWith('Mac')?'⌘ K':'Ctrl K'}</kbd>}
  </div>
}

export type EmojiProps={
  shortcuts:[string,string][], onSend:(value:string)=>Promise<boolean>,
  onInsert:(symbol:string,keep:boolean)=>void,onClose:()=>void,phone:boolean
}
const emojiModes=[{value:'insert',label:'插入表情'},{value:'instant',label:'快捷发送'}]
export function EmojiSurface({shortcuts,onSend,onInsert,onClose,phone}:EmojiProps){
  const [mode,setMode]=useState('insert')
  const [busy,setBusy]=useState(false)
  const [error,setError]=useState('')
  const [target,setTarget]=useState('')
  return <>
    <header>
      <SegmentedControl value={mode} label="表情用法" onValueChange={setMode} options={emojiModes}/>
      <button type="button" aria-label="关闭表情" onClick={onClose}><X size={18}/></button>
    </header>
    {mode==='insert' ?
      <EmojiPicker storageKey={null} searchPlaceholder="搜索表情" autoFocus={!phone}
        onSelect={(item,e)=>onInsert(item.emoji,e.shiftKey)}/>
      : <div className="quick-stickers">
        {shortcuts.map(([symbol,label])=><button key={symbol} type="button" disabled={busy}
          aria-label={'发送表情：'+label} onClick={async()=>{
            setBusy(true);setTarget(symbol);setError('')
            try{if (!await onSend(symbol)) setError('暂时无法发送，请稍后再试')}
            finally {setBusy(false)}
          }}>
          <span aria-hidden="true">{symbol}</span>{busy && target===symbol?'发送中':label}
        </button>)}
        {error && <p role="status">{error}</p>}
      </div>}
  </>
}
