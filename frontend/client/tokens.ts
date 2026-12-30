export const motionTokens = {
  spring: {
    morph: { type:'spring', stiffness:475, damping:37, mass:.88 },
    snappy: { type:'spring', stiffness:550, damping:31, mass:.7 },
    smooth: { type:'spring', stiffness:430, damping:38, mass:.96 }
  },
  blur: {subtle:2},
  duration: {standard:.2,instant:.09, fast:.135, exit:.115},
  stagger: {item:.016},
  ease: {standard:[.2,0,0,1],enter:[.16,1,.3,1]},
} as const
