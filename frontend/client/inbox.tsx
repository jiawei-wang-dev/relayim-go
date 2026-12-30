import { Fragment, useLayoutEffect, useRef } from 'react'
import { BellOff, Ellipsis, Pin } from 'lucide-react'
import SegmentedControl from './arc/segmented-control/segmented-control'
import { SearchField } from './arc/search-field/search-field'
import { Tabs, TabsList, TabsTrigger } from './tabs'

// RelayIM's visibleThreads already supplies the desired sort order and filtering.
// Keep selection, preferences and unread state in the messaging client.
type Thread = {
  key: string
  name: string
  color: number
  time?: string
  unread?: number
  mention?: boolean
  draft?: string
  preview?: string
  kind: number
}
type Options = { pinned?: boolean, muted?: boolean, manualUnread?: boolean }
type ConversationProps = {
  items: Thread[]
  current?: string
  preferences: Map<string, Options>
  showPreview: boolean
  sections: boolean
  empty?: HTMLElement
  draw: (host: HTMLElement, name: string, color: number) => void
  timeLabel: (value?: string) => string
  open: (thread: Thread) => void
  manage?: (thread: Thread) => void
}

function Summary({thread}: {thread: Thread}) {
  if (thread.draft) return <><b className="draft-flag">草稿</b>{thread.draft}</>
  const fallback = thread.kind ? '群聊' : '私聊'
  return <>{thread.mention && <b className="mention-flag">@我 </b>}{thread.preview || fallback}</>
}

function Conversation({thread, view}: {thread: Thread, view: ConversationProps}) {
  const portrait = useRef<HTMLSpanElement>(null)
  const {key, name, color, time} = thread
  const {draw, manage} = view
  useLayoutEffect(() => {
    if (portrait.current) draw(portrait.current, name, color)
  }, [draw, name, color, key])

  const settings = view.preferences.get(key)
  const count = settings?.muted ? 0 : Number(thread.unread || 0)
  const marked = !settings?.muted && settings?.manualUnread
  const active = key === view.current
  const timestamp = time && Number.isFinite(Date.parse(time)) ? time : undefined
  let classes = 'thread'
  if (active) classes += ' active'
  if (marked || count) classes += ' has-unread'

  const content = <button className={classes} type="button" data-thread-key={key}
      aria-current={active || undefined} onClick={() => view.open(thread)}>
    <span ref={portrait} className="avatar" aria-hidden="true" />
    <strong>
      <span className="truncate">{name}</span>
      {settings?.pinned && <span className="pin" role="img" aria-label="已置顶"><Pin size={13}/></span>}
      {settings?.muted && <span className="mute" role="img" aria-label="免打扰"><BellOff size={13}/></span>}
    </strong>
    <small>{view.showPreview ? <Summary thread={thread}/> : '消息预览已隐藏'}</small>
    <time dateTime={timestamp} title={timestamp && new Date(timestamp).toLocaleString('zh-CN',{hour12:false})}>
      {view.timeLabel(time)}
    </time>
    {count > 0 ? <span className="badge" aria-label={count + ' 条未读'}>{count > 99 ? '99+' : count}</span>
      : marked && <span className="badge" aria-label="标为未读">·</span>}
  </button>
  if (!manage) return content
  return <div className="thread-item">
    {content}
    <button className="thread-menu" type="button" aria-label="会话选项" aria-haspopup="dialog"
      title={'管理「' + name + '」'} aria-description={'管理「' + name + '」'} onClick={() => manage(thread)}>
      <Ellipsis size={18}/>
    </button>
  </div>
}

function EmptyInbox({content}: {content: HTMLElement}) {
  const host = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => { host.current?.replaceChildren(content) }, [content])
  return <div className="empty-host" ref={host}/>
}

export function Conversations(view: ConversationProps) {
  if (view.empty) return <EmptyInbox content={view.empty}/>
  const {items, preferences} = view
  const firstRecent = view.sections ? items.findIndex(t => !preferences.get(t.key)?.pinned) : -1
  return items.map((thread, i) => <Fragment key={thread.key}>
    {firstRecent > 0 && i === 0 && <h2 className="inbox-section">置顶</h2>}
    {firstRecent > 0 && i === firstRecent && <h2 className="inbox-section">最近会话</h2>}
    <Conversation thread={thread} view={view}/>
  </Fragment>)
}

const filters=[['all','全部'],['unread','未读'],['group','群聊'],['hidden','已隐藏']].map(([value,label])=>({value,label}))
export function ConversationFilters({value,onChange}:{value:string,onChange:(v:string)=>void}){
  // Keep historical RelayIM selectors out of Arc's implementation.
  useLayoutEffect(()=>{
    for(const button of document.querySelectorAll<HTMLElement>('#tabs-host button[data-value]'))
      button.dataset.tab=button.dataset.value
  },[])
  return <SegmentedControl label="会话筛选" className="conversation-tabs" options={filters}
    value={value} onValueChange={onChange} fullWidth/>
}

type SharedProps = {
  value:string, photos:number, files:number, onChange:(tab:string)=>void,
  query:string, onQuery:(raw:string)=>void
}
export function ResourceTabs({value,photos,files,onChange,query,onQuery}:SharedProps){
  return <>
    <Tabs value={value} onValueChange={onChange}>
      <TabsList aria-label="会话资料" loop>
        {[['overview','概览',0],['photos','照片',photos],['file','文件',files]].map(([key,label,n])=>
          <TabsTrigger key={key} data-resource={key} value={String(key)} aria-controls="info-content" onClick={()=>onChange(String(key))}>
            {label}{Number(n)>0 && <small className="resource-count">{Number(n)>99?'99+':n}</small>}
          </TabsTrigger>)}
      </TabsList>
    </Tabs>
    {value!=='overview' && <div className="resource-filter">
      <SearchField id="resource-query" maxLength={120} placeholder={value==='file'?'文件名、发送人或消息':'发送人或照片说明'}
        label="筛选已加载的共享内容" value={query} onValueChange={onQuery}
        autoComplete="off" aria-controls="info-content"/>
    </div>}
  </>
}
