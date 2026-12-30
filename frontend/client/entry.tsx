import { createRef } from 'react'
import type { ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import type { Root } from 'react-dom/client'
import { flushSync } from 'react-dom'
import { Conversations,ConversationFilters,ResourceTabs } from './inbox'
import { ChatComposer,ReactionPicker } from './chat-thread'
import type { ComposerHandle } from './chat-thread'
import { CommandPalette } from './command-palette'
import { MessagesSquare, UsersRound, Bookmark, Bell, Settings, SquarePen, RefreshCw, CloudUpload,
  Search, PanelRight, ChevronLeft, Ellipsis, MonitorSmartphone } from 'lucide-react'
import {ConversationSearch,Participants,EmojiSurface} from './conversation-tools'
import {ChevronDown, ChevronUp, X} from 'lucide-react'
export {forgetLocalEmoji} from './arc/emoji-picker/emoji-picker'
import './palette.css'
import './relay.css'
import './coast.css'
import './inspector.css'
import './panels.css'
export {threadRows} from './chat-thread'
const roots=new WeakMap<HTMLElement,Root>()
function mount(host:HTMLElement,view:ReactNode){
  let root=roots.get(host)
  if(!root) {root=createRoot(host);roots.set(host,root)}
  root.render(view)
}
const el=(id:string)=>document.getElementById(id)!
const composer=createRef<ComposerHandle>()
export function mountUI(){
  flushSync(()=>{
    mount(el('inbox-search'),<ConversationSearch value="" onQuery={()=>{}}/>)
    for(const [id,Glyph] of [['search-close',X],['info-close',X],['match-prev',ChevronUp],['match-next',ChevronDown]] as const)
      mount(el(id),<Glyph aria-hidden="true" size={18} strokeWidth={1.9}/>)
    mount(document.querySelector('.compose-box')!,<ChatComposer ref={composer}/>)
    mount(el('message-search-form'),<CommandPalette/>)
    const icons={home:MessagesSquare, reload:RefreshCw,'social-open':UsersRound,'library-open':Bookmark,
      'pending-open':CloudUpload,'notifications-open':Bell,settings:Settings,'new-chat':SquarePen,
      back:ChevronLeft, 'peer-toggle':MonitorSmartphone,'message-search':Search,members:UsersRound,
      'conversation-manage':Ellipsis,'info-toggle':PanelRight}
    for(const [id,Icon] of Object.entries(icons)){
      const old=el(id)?.querySelector('svg')
      if(!old)continue
      const host=document.createElement('span')
      host.className='relay-icon'
      old.replaceWith(host)
      mount(host,<Icon aria-hidden="true" strokeWidth={1.85} className="icon"/>)
    }
  })
}
export function renderInbox({filter,onFilter,query,onQuery,...props}: Parameters<typeof Conversations>[0] & {
  filter:string, onFilter:(value:string)=>void, query:string, onQuery:(value:string)=>void
}){
  flushSync(()=>{
    mount(el('inbox-search'),<ConversationSearch value={query} onQuery={onQuery}/>)
    mount(el('tabs-host'),<ConversationFilters value={filter} onChange={onFilter}/>)
    mount(el('threads'),<Conversations {...props}/>)
  })
  // Defer input mirror updates, leaving the browser's composition state intact.
  composer.current?.sync()
}
export function renderPicker(host:HTMLElement,props:any){
  flushSync(()=>mount(host,props?<ReactionPicker {...props}/>:null))
}
export function renderResourceTabs(props:Parameters<typeof ResourceTabs>[0]|null){
  flushSync(()=>mount(el('info-tabs'),props?<ResourceTabs {...props}/>:null))
}

export function renderParticipants(props:Parameters<typeof Participants>[0]|null){
  flushSync(()=>mount(el('participant-stack'),props?<Participants {...props}/>:null))
}
export function renderEmoji(props:Parameters<typeof EmojiSurface>[0]|null){
  flushSync(()=>mount(el('stickers'),props?<EmojiSurface {...props}/>:null))
}
