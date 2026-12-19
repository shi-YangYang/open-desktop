import { $ } from '../dom'
import { Viewer } from './Viewer'

export function setupViewers({canOpen,selectPage,statusNow}){
  const sessions=new Map();
  const bind=$('viewer-bind'),name=$('viewer-name');
  bind.onchange=()=>{
    name.hidden=!bind.checked;
    name.required=bind.checked;
    if(bind.checked)name.focus();
  };
  function takeViewerName(){
    const value=bind.checked?name.value.trim():'';
    bind.checked=false;
    name.value='';
    name.hidden=true;
    name.required=false;
    return value;
  }
  let activeViewer,sequence=0;
  function activate(view){
    if(activeViewer&&activeViewer!==view){
      activeViewer.background(true);
      activeViewer.root.hidden=true;
      sessions.get(activeViewer)?.removeAttribute('aria-current');
    }
    activeViewer=view;
    $('control-launch').hidden=!!view;
    if(view){
      view.root.hidden=false;
      view.background($('control').hidden);
      const tab=sessions.get(view);
      tab.setAttribute('aria-current','page');
      tab.scrollIntoView?.({block:'nearest',inline:'nearest'});
    }
  }
  const show=visible=>activeViewer?.background(!visible);
  const closeViewers=()=>{
    for(const view of [...sessions.keys()])view.close();
    $('control-link').value='';
    $('tab-note').textContent='';
    takeViewerName();
  };
  window.addEventListener('pagehide',closeViewers);
  $('new-view').onclick=()=>{activate(null);$('control-link').focus();};
  $('control-launch').onsubmit=e=>{
    e.preventDefault();
    if(activeViewer)return;
    const link=$('control-link').value.trim();
    if(!link)return;
    $('control-link').value='';
    openRemote({link,relayOnly:$('relay-only').checked,bindName:takeViewerName()});
  };
  function bindTabLabel(view,tab,original){
    const label=tab.querySelector('.tab-label'),rename=tab.querySelector('.rename'),close=tab.querySelector('.dismiss');
    const editor=view.editor,input=editor.querySelector('input');
    let alias='';
    function update(){
      label.textContent=alias||original;
      label.title=alias?alias+' · '+original:original;
      close.setAttribute('aria-label','断开 '+label.title);
      rename.setAttribute('aria-label','备注 '+label.title);
    }
    editor.querySelector('bdi').textContent=original;
    editor.querySelector('button[type=button]').onclick=()=>editor.close();
    editor.querySelector('form').onsubmit=e=>{
      e.preventDefault();
      if(!editor.open||view!==activeViewer||view.closed)return;
      alias=input.value.trim();
      update();
      editor.close();
      tab.scrollIntoView({block:'nearest',inline:'nearest'});
    };
    rename.onclick=()=>{
      if(view!==activeViewer||view.closed||view.backgrounded)return;
      view.releaseKeys();
      input.value=alias;
      editor.showModal();
      input.select();
    };
    update();
  }
  function openRemote(request,name){
    if(!canOpen())return;
    selectPage('control');
    if(sessions.size>=6){$('tab-note').textContent='最多同时连接 6 台设备。';return;}
    $('control-error').textContent=$('tab-note').textContent='';
    const tab=document.createElement('div'),label=document.createElement('button'),close=document.createElement('button');
    tab.className='tab';
    label.className='tab-label';
    const rename=document.createElement('button');
    rename.textContent='✎';rename.className='rename';rename.title='标签备注 · 仅本次连接';
    rename.setAttribute('aria-haspopup','dialog');
    close.textContent='×';close.className='dismiss';
    tab.append(label,rename,close);
    $('view-tabs').insertBefore(tab,$('new-view'));$('view-tabs').hidden=false;
    const root=$('viewer-template').content.firstElementChild.cloneNode(true);
    $('viewers').append(root);
    const view=new Viewer(root,request,reason=>{
      tab.remove();
      sessions.delete(view);
      if(activeViewer===view){activeViewer=null;activate([...sessions.keys()].at(-1));}
      $('view-tabs').hidden=!sessions.size;
      $('new-view').disabled=sessions.size>=6;
      if(reason)$('tab-note').textContent=label.title+' · '+reason;
      statusNow();
    });
    bindTabLabel(view,tab,name||'设备 '+(++sequence));
    sessions.set(view,tab);
    label.onclick=()=>activate(view);
    close.onclick=()=>view.close();
    $('new-view').disabled=sessions.size>=6;
    activate(view);
    statusNow();
  }
  return {openRemote,show,close:closeViewers};
}
