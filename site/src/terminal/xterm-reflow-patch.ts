/**
 * Build-time patch for @xterm/xterm@6.0.0 Buffer._reflowSmaller and Buffer._reflowLarger.
 *
 * Upstream defect in @xterm/xterm@6.0.0 (lib/xterm.mjs):
 * - Buffer._reflowSmaller shifts this.y / this.ybase / this.savedY downward for EVERY
 *   wrapped line in the buffer, even lines strictly BELOW the active cursor (e.g. inline
 *   TUI rows beneath the prompt row). Shrinking width while an inline widget is open
 *   teleports the cursor downward by +K rows so the next CR+ED erase strands duplicate
 *   prompt/candidate copies in scrollback.
 * - Buffer._reflowLargerAdjustViewport shifts this.y / this.savedY upward by ALL removed
 *   wrapped lines, including lines strictly below the cursor, pulling the cursor upward
 *   into preceding shell output on widening.
 *
 * Fix:
 * - In _reflowSmaller, rebuild the reflowed line list without mid-loop pops, compute the
 *   exact post-reflow cursor row (zOrigCur + zAddedAboveCur - zTrimmed), trim trailing
 *   blank rows below the cursor, and never let lines below the cursor scroll the active
 *   cursor row off the top of the viewport.
 * - In _reflowLarger, track removed rows strictly above cursor/savedY separately so
 *   unwrapping rows below the cursor never pulls the cursor upward.
 *
 * Throws loudly at build time if @xterm/xterm is upgraded and the upstream body changes.
 */

const ORIGINAL_REFLOW_BLOCK = [
  '_reflowLarger(t,e){let i=this._optionsService.rawOptions.reflowCursorLine,r=sl(this.lines,this._cols,t,this.ybase+this.y,this.getNullCell(X),i);if(r.length>0){let n=ol(this.lines,r);ll(this.lines,n.layout),this._reflowLargerAdjustViewport(t,e,n.countRemoved)}}',
  '_reflowLargerAdjustViewport(t,e,i){let r=this.getNullCell(X),n=i;for(;n-- >0;)this.ybase===0?(this.y>0&&this.y--,this.lines.length<e&&this.lines.push(new Ze(t,r))):(this.ydisp===this.ybase&&this.ydisp--,this.ybase--);this.savedY=Math.max(this.savedY-i,0)}',
  '_reflowSmaller(t,e){let i=this._optionsService.rawOptions.reflowCursorLine,r=this.getNullCell(X),n=[],o=0;for(let l=this.lines.length-1;l>=0;l--){let a=this.lines.get(l);if(!a||!a.isWrapped&&a.getTrimmedLength()<=t)continue;let u=[a];for(;a.isWrapped&&l>0;)a=this.lines.get(--l),u.unshift(a);if(!i){let I=this.ybase+this.y;if(I>=l&&I<l+u.length)continue}let h=u[u.length-1].getTrimmedLength(),c=al(u,this._cols,t),d=c.length-u.length,_;this.ybase===0&&this.y!==this.lines.length-1?_=Math.max(0,this.y-this.lines.maxLength+d):_=Math.max(0,this.lines.length-this.lines.maxLength+d);let p=[];for(let I=0;I<d;I++){let k=this.getBlankLine(X,!0);p.push(k)}p.length>0&&(n.push({start:l+u.length+o,newLines:p}),o+=p.length),u.push(...p);let m=c.length-1,f=c[m];f===0&&(m--,f=c[m]);let A=u.length-d-1,R=h;for(;A>=0;){let I=Math.min(R,f);if(u[m]===void 0)break;if(u[m].copyCellsFrom(u[A],R-I,f-I,I,!0),f-=I,f===0&&(m--,f=c[m]),R-=I,R===0){A--;let k=Math.max(A,0);R=ri(u,k,this._cols)}}for(let I=0;I<u.length;I++)c[I]<t&&u[I].setCell(c[I],r);let O=d-_;for(;O-- >0;)this.ybase===0?this.y<e-1?(this.y++,this.lines.pop()):(this.ybase++,this.ydisp++):this.ybase<Math.min(this.lines.maxLength,this.lines.length+o)-e&&(this.ybase===this.ydisp&&this.ydisp++,this.ybase++);this.savedY=Math.min(this.savedY+d,this.ybase+e-1)}if(n.length>0){let l=[],a=[];for(let f=0;f<this.lines.length;f++)a.push(this.lines.get(f));let u=this.lines.length,h=u-1,c=0,d=n[c];this.lines.length=Math.min(this.lines.maxLength,this.lines.length+o);let _=0;for(let f=Math.min(this.lines.maxLength-1,u+o-1);f>=0;f--)if(d&&d.start>h+_){for(let A=d.newLines.length-1;A>=0;A--)this.lines.set(f--,d.newLines[A]);f++,l.push({index:h+1,amount:d.newLines.length}),_+=d.newLines.length,d=n[++c]}else this.lines.set(f,a[h--]);let p=0;for(let f=l.length-1;f>=0;f--)l[f].index+=p,this.lines.onInsertEmitter.fire(l[f]),p+=l[f].amount;let m=Math.max(0,u+o-this.lines.maxLength);m>0&&this.lines.onTrimEmitter.fire(m)}}',
].join('')

const PATCHED_REFLOW_BLOCK = [
  '_reflowLarger(t,e){let i=this._optionsService.rawOptions.reflowCursorLine,zCur=this.ybase+this.y,r=sl(this.lines,this._cols,t,zCur,this.getNullCell(X),i);if(r.length>0){let zAboveCur=0,zAboveSaved=0;for(let k=0;k<r.length;k+=2){let zIdx=r[k],zCnt=r[k+1];if(zIdx<zCur)zAboveCur+=Math.min(zCnt,zCur-zIdx);if(zIdx<this.savedY)zAboveSaved+=Math.min(zCnt,this.savedY-zIdx)}let n=ol(this.lines,r);ll(this.lines,n.layout),this._reflowLargerAdjustViewport(t,e,n.countRemoved,zAboveCur,zAboveSaved)}}',
  '_reflowLargerAdjustViewport(t,e,i,zAboveCur=i,zAboveSaved=i){let r=this.getNullCell(X),zOrigCur=this.ybase+this.y,zAtBottom=this.ydisp===this.ybase;for(;this.lines.length<e;)this.lines.push(new Ze(t,r));let zNewYbase=Math.max(0,this.lines.length-e);this.ybase=zNewYbase,this.ydisp=zAtBottom?zNewYbase:Math.max(0,Math.min(this.ydisp,zNewYbase));let zNewCur=Math.max(0,zOrigCur-zAboveCur);this.y=Math.max(0,Math.min(e-1,zNewCur-zNewYbase)),this.savedY=Math.max(this.savedY-zAboveSaved,0)}',
  '_reflowSmaller(t,e){let i=this._optionsService.rawOptions.reflowCursorLine,r=this.getNullCell(X),n=[],o=0,zOrigCur=this.ybase+this.y,zOrigSaved=this.savedY,zAddedAboveCur=0,zAddedAboveSaved=0;for(let l=this.lines.length-1;l>=0;l--){let a=this.lines.get(l);if(!a||!a.isWrapped&&a.getTrimmedLength()<=t)continue;let u=[a];for(;a.isWrapped&&l>0;)a=this.lines.get(--l),u.unshift(a);if(!i&&zOrigCur>=l&&zOrigCur<l+u.length)continue;let zOrigEnd=l+u.length-1,h=u[u.length-1].getTrimmedLength(),c=al(u,this._cols,t),d=c.length-u.length;if(d<=0)continue;if(zOrigEnd<zOrigCur)zAddedAboveCur+=d;if(zOrigEnd<zOrigSaved)zAddedAboveSaved+=d;let p=[];for(let I=0;I<d;I++){let k=this.getBlankLine(X,!0);p.push(k)}n.push({start:l+u.length+o,newLines:p}),o+=p.length,u.push(...p);let m=c.length-1,f=c[m];f===0&&(m--,f=c[m]);let A=u.length-d-1,R=h;for(;A>=0;){let I=Math.min(R,f);if(u[m]===void 0)break;if(u[m].copyCellsFrom(u[A],R-I,f-I,I,!0),f-=I,f===0&&(m--,f=c[m]),R-=I,R===0){A--;let k=Math.max(A,0);R=ri(u,k,this._cols)}}for(let I=0;I<u.length;I++)c[I]<t&&u[I].setCell(c[I],r)}if(n.length>0){let zAtBottom=this.ydisp===this.ybase,l=[],a=[];for(let f=0;f<this.lines.length;f++)a.push(this.lines.get(f));let u=this.lines.length,h=u-1,c=0,d=n[c];this.lines.length=Math.min(this.lines.maxLength,this.lines.length+o);let _=0;for(let f=Math.min(this.lines.maxLength-1,u+o-1);f>=0;f--)if(d&&d.start>h+_){for(let A=d.newLines.length-1;A>=0;A--)this.lines.set(f--,d.newLines[A]);f++,l.push({index:h+1,amount:d.newLines.length}),_+=d.newLines.length,d=n[++c]}else this.lines.set(f,a[h--]);let p=0;for(let f=l.length-1;f>=0;f--)l[f].index+=p,this.lines.onInsertEmitter.fire(l[f]),p+=l[f].amount;let zTrimmed=Math.max(0,u+o-this.lines.maxLength);zTrimmed>0&&this.lines.onTrimEmitter.fire(zTrimmed);let zNewCur=Math.max(0,zOrigCur+zAddedAboveCur-zTrimmed),zNewSaved=Math.max(0,zOrigSaved+zAddedAboveSaved-zTrimmed);for(;this.lines.length>e&&this.lines.length-1>zNewCur&&this.lines.get(this.lines.length-1).getTrimmedLength()===0;)this.lines.pop();let zNewYbase=Math.max(0,this.lines.length-e);if(zNewYbase>zNewCur){zNewYbase=zNewCur;for(;this.lines.length>zNewYbase+e;)this.lines.pop()}this.ybase=zNewYbase,this.ydisp=zAtBottom?zNewYbase:Math.max(0,Math.min(this.ydisp+zAddedAboveCur-zTrimmed,zNewYbase)),this.y=Math.max(0,Math.min(e-1,zNewCur-zNewYbase)),this.savedY=Math.min(zNewSaved,this.ybase+e-1)}}',
].join('')

export function patchXtermReflowSource(code: string): string {
  if (!code.includes(ORIGINAL_REFLOW_BLOCK)) {
    throw new Error(
      'xterm-reflow-patch: expected @xterm/xterm@6.0.0 reflow implementation not found; '
      + 'verify whether the upgraded @xterm/xterm version already fixes cursor-below reflow.',
    )
  }
  return code.replace(ORIGINAL_REFLOW_BLOCK, PATCHED_REFLOW_BLOCK)
}
