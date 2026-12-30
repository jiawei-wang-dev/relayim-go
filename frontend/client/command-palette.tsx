// CollectUI · Arc / command-palette: controlled active result, keyboard
// selection, scroll into view and native searchbox. Supply RelayIM's already ordered
// result nodes so history paging and return-to-message use one source.
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { KeyboardEvent as ReactKeyboardEvent } from 'react'
import { Search } from 'lucide-react'

export function CommandPalette(){
  const inputId='find-in-chat'
  const inputRef=useRef<HTMLInputElement>(null)
  const [activeIndex,setActiveIndex]=useState<number|null>(null)
  const [filtered,setFiltered]=useState<HTMLButtonElement[]>([])
  const keyboardMove=useRef(false)
  const safeActiveIndex=activeIndex==null?-1:Math.min(activeIndex,filtered.length-1)
  const activeId=filtered[safeActiveIndex]?.id
  useLayoutEffect(()=>{
    const results=document.getElementById('search-results')!
    let serial=0
    const update=()=>{
      const list=Array.from(results.querySelectorAll<HTMLButtonElement>('button.search-result'))
      list.forEach(item=>{
        if (!item.id) item.id=inputId+'-'+(++serial)
        item.setAttribute('role','option')
      })
      setFiltered(list)
      setActiveIndex(null)
    }
    const observer=new MutationObserver(update)
    observer.observe(results,{childList:true})
    update()
    return ()=>observer.disconnect()
  },[])
  useEffect(()=>{
    filtered.forEach((node,i)=>node.setAttribute('aria-selected',String(i===safeActiveIndex)))
    if (!activeId || !keyboardMove.current) return
    document.getElementById(activeId)?.scrollIntoView({block:'nearest'})
    keyboardMove.current=false
  },[filtered,safeActiveIndex,activeId])
  function choose(item:HTMLButtonElement) {
    if(item.isConnected) item.click()
    setActiveIndex(null)
  }
  function handleKeyDown(event:ReactKeyboardEvent<HTMLInputElement>){
    if(event.nativeEvent.isComposing || event.nativeEvent.keyCode===229 || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey)return
    if (["ArrowDown","ArrowUp","Home","End"].includes(event.key)) keyboardMove.current=true
    if (!filtered.length) return
    if (event.key === "ArrowDown") { event.preventDefault(); setActiveIndex(Math.min(safeActiveIndex + 1, Math.max(filtered.length - 1, 0))) }
    if (event.key === "ArrowUp") { event.preventDefault(); setActiveIndex(safeActiveIndex<0?filtered.length-1:Math.max(safeActiveIndex - 1, 0)) }
    // Preserve normal caret navigation until a result has been selected.
    if (safeActiveIndex < 0) return
    if (event.key === "Home") { event.preventDefault(); setActiveIndex(0) }
    if (event.key === "End") { event.preventDefault(); setActiveIndex(Math.max(filtered.length - 1, 0)) }
    const target=filtered[safeActiveIndex]
    if (event.key === "Enter" && target) {event.preventDefault();choose(target)}
  }
  return <>
    <label className="command-field" htmlFor={inputId}>
      <Search width={18} height={18} strokeWidth={1.8} aria-hidden="true"/>
      <input ref={inputRef} id={inputId} name="query" type="search"
        aria-label="消息关键词" aria-autocomplete="list" aria-describedby="search-status"
        aria-controls="search-results" aria-activedescendant={activeId}
        onInput={()=>setActiveIndex(null)} onKeyDown={handleKeyDown} placeholder="输入关键词"
        autoComplete="off" required maxLength={120} />
    </label>
    <button type="submit">搜索</button>
  </>
}
