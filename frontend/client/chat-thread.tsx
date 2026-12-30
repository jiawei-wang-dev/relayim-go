// Adapted from CollectUI · Arc / chat-thread. Reuse the measuring mirror,
// send motion, date/author grouping and picker. Keep RelayIM forms, IME,
// transfers, read anchors, native context sheet and server delivery state.
import {forwardRef, useRef, useState, useLayoutEffect, useImperativeHandle} from 'react'
import type {RefObject} from 'react'
import {animate, AnimatePresence, motion, useReducedMotion, useMotionValue} from 'motion/react'
import {Send, Paperclip, Smile, AtSign} from 'lucide-react'
import {motionTokens} from './tokens'
const {spring,duration}=motionTokens
const GROW=spring.smooth, POP=spring.snappy
const standard:[number,number,number,number]=[...motionTokens.ease.standard]
function useAutoHeight(mirror: RefObject<HTMLElement | null>, maxHeight: number, reduced: boolean) {
  const height = useMotionValue<number | "auto">("auto");
  const measured = useRef(false);
  useLayoutEffect(() => {
    const node = mirror.current;
    if (!node) return;
    const fit = () => {
      if (!node.offsetHeight) return; const target = Math.min(maxHeight, node.offsetHeight);
      if (!measured.current || reduced) { height.jump(target); measured.current = true; return; }
      animate(height, target, GROW);
    };
    fit();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(fit);
    observer.observe(node);
    return () => observer.disconnect();
  }, [height, maxHeight, mirror, reduced]);
  return height;
}

export type ComposerHandle = { sync:()=>void }
export const ChatComposer = forwardRef<ComposerHandle>(function ChatComposer(_,ref){
  const reduced=!!useReducedMotion()
  const mirrorRef = useRef<HTMLDivElement>(null)
  const areaRef = useRef<HTMLTextAreaElement>(null)
  const height = useAutoHeight(mirrorRef, 5 * 24 + 18, reduced)
  const [text,setText]=useState('')
  const ready=text.trim().length>0
  // Promote a long draft above the toolbar. Its threshold does not depend
  // on the textarea's new width, so a resize cannot oscillate between layouts.
  const expanded=text.includes('\n') || text.length>38 ? 'full' : text.length>11 ? 'narrow' : undefined
  // The app also writes the textarea when restoring a draft or switching chats.
  // Never bind its 'value' to a second state or reset the user's selection.
  useImperativeHandle(ref,()=>({sync:()=>setText(areaRef.current?.value || '')}),[])
  return <>
    <input id="attachment" type="file" hidden/>
    <button type="button" id="attach" aria-label="添加本地附件" title="添加图片或文件 · 仅本地演示"><Paperclip size={20}/></button>
    <button id="sticker-toggle" type="button" aria-label="表情包" title="表情" aria-haspopup="dialog" aria-controls="stickers" aria-expanded="false"><Smile size={21}/></button>
    <button id="mention-open" type="button" aria-label="提醒群成员" title="提醒群成员" aria-controls="mention-choices" aria-expanded="false" hidden><AtSign size={20}/></button>
    <motion.div className="composer-field" data-expanded={expanded} style={{height}}>
      <div ref={mirrorRef} className="composer-mirror" aria-hidden="true">{text}{"\u200b"}</div>
      <textarea id="draft" ref={areaRef} rows={1} maxLength={2000} aria-label="消息内容" placeholder="发消息…"
        onInput={event=>setText(event.currentTarget.value)}/>
    </motion.div>
    <button type="submit" id="send" data-ready={ready || undefined} aria-label="发送">
      <span className="send-label">发送</span>
      <AnimatePresence initial={false} mode="popLayout">
        <motion.span key={String(ready)} className="send-icon"
          initial={reduced ? false : {opacity:0,y:14}} animate={{opacity:1,y:0}}
          exit={reduced ? {opacity:0,transition:{duration:0}} : {opacity:0,y:-18,transition:{duration:duration.fast,ease:standard}}}
          transition={reduced ? {duration:0}:spring.snappy}>
          <Send size={17} strokeWidth={2.1}/>
        </motion.span>
      </AnimatePresence>
    </button>
  </>
})

type ChatMessage = {mine?:boolean, createdTime:string, senderId?:string, author?:string}
export function threadRows(messages:ChatMessage[],dayKey:(created:string)=>string,isGroup:boolean,demo:boolean){
  const out:{message:ChatMessage,label:string,first:boolean,last:boolean,dayBreak:boolean}[]=[]
  let lastDay:string|undefined
  const sameAuthor=(a:ChatMessage,b:ChatMessage)=>Boolean(a.mine)===Boolean(b.mine) &&
    (a.mine || !isGroup || (demo?a.author===b.author:a.senderId!=null && String(a.senderId)===String(b.senderId)))
  messages.forEach((message,index)=>{
    const key=dayKey(message.createdTime)
    const joins=(other:ChatMessage|undefined,delta:number)=> {
      if(!other || !sameAuthor(message,other))return false
      const gap=delta*(Date.parse(other.createdTime)-Date.parse(message.createdTime))
      return gap>=0 && gap<180000 && dayKey(other.createdTime)===key
    }
    out.push({message,label:key,dayBreak:key!==lastDay,first:!joins(messages[index-1],-1),last:!joins(messages[index+1],1)})
    lastDay=key
  })
  return out
}
export function ReactionPicker({reactions,selected,onPick}:{reactions:string[],selected?:string,onPick:(emoji:string)=>void}){
  const [active,setActive]=useState(0)
  const reduced=useReducedMotion()
  return <>{reactions.map((emoji,index)=><motion.button key={emoji} type="button" aria-label={'回应 '+emoji}
    data-emoji-index={index} tabIndex={index===active?0:-1} aria-pressed={selected===emoji}
    initial={reduced?false:{opacity:0,y:6}} animate={{opacity:1,y:0}}
    transition={{...POP,delay:reduced?0:index*motionTokens.stagger.item}}
    onFocus={()=>setActive(index)} onClick={()=>onPick(emoji)}>{emoji}</motion.button>)}</>
}
