import { $ } from './dom'

export function setupDevices({openRemote,selectPage,statusNow}){
  let enabled=false,version=0,busy=false,latest=[],timer,locked=false,canView=true;
  const list=$('device-list'),search=$('device-search'),onlineOnly=$('device-online'),role=$('device-role');
  const cards=[];
  const expiry=new Intl.DateTimeFormat('zh-CN',{month:'numeric',day:'numeric',hour:'2-digit',minute:'2-digit',hour12:false});
  const trusted=row=>row.role==='host'&&row.trustedUntil*1000>Date.now();
  const returning=row=>row.role==='host'?trusted(row):row.canReturn;
  const dialog=$('device-code'),input=$('code-entry'),output=$('code-value');
  let codeTarget,codeTimer;
  function showCode(row,code=''){
    if(!enabled||dialog.open||(code?locked:!canView))return;
    codeTarget=row;
    $('code-title').textContent=code?'设备验证码':'连接「'+row.host+'」';
    $('code-hint').textContent=code?'仅限「'+row.viewer+'」，5 分钟内可用一次。':'在被控电脑的设备列表中查看验证码。';
    $('code-cancel').textContent=code?'关闭':'取消';
    $('code-connect').hidden=!!code;
    input.disabled=input.hidden=!!code;
    input.value='';
    output.hidden=!code;
    output.textContent=code;
    dialog.showModal();
    if(code)codeTimer=setTimeout(()=>dialog.close(),300000);
    else input.focus();
  }
  dialog.onclose=()=>{
    clearTimeout(codeTimer);
    output.textContent=input.value='';
    codeTarget=null;
  };
  $('code-cancel').onclick=()=>dialog.close();
  dialog.querySelector('form').onsubmit=event=>{
    event.preventDefault();
    if(input.disabled||!codeTarget||!canView)return;
    const row=codeTarget,code=input.value;
    dialog.close();
    openRemote({device:row.id,code,relayOnly:$('relay-only').checked},row.host);
  };
  async function connect(id){
    // A disconnect on the other computer can predate the next directory poll.
    await refresh();
    const row=latest.find(item=>item.id===id);
    if(!row||row.connected||!canView||!row.hostOnline||row.rights?.enabled===false)return;
    if(row.needsCode)showCode(row);
    else openRemote({device:id,relayOnly:$('relay-only').checked},row.host);
  }
  function filter(){
    const query=search.value.trim().toLowerCase();
    let shown=0;
    for(const {card,row,name,available} of cards){
      const match=(!onlineOnly.checked||available)&&(!role.value||row.role===role.value)&&
        (!query||name.toLowerCase().includes(query)||row.id.toLowerCase().includes(query));
      card.hidden=!match&&!row.connected&&!row.request;
      if(!card.hidden)shown++;
    }
    $('device-filters').hidden=!cards.length;
    $('device-clear').hidden=!query&&!onlineOnly.checked&&!role.value;
    $('device-empty').hidden=!!shown;
    $('device-empty').textContent=cards.length?'没有匹配的设备':'暂无绑定设备';
  }
  function resetFilter(){
    search.value=role.value='';
    onlineOnly.checked=false;
    filter();
  }
  search.oninput=onlineOnly.onchange=role.onchange=filter;
  $('device-clear').onclick=resetFilter;

  function render(){
    const pending=latest.some(row=>row.request&&row.role==='host'&&!trusted(row)&&!(row.verified&&row.rights?.unattended));
    $('device-tab').toggleAttribute('data-waiting',pending);
    list.replaceChildren();
    cards.length=0;
    for(const row of latest){
      const host=row.role==='host',online=host?row.viewerOnline:row.hostOnline;
      const name=host?row.viewer:row.host;
      const allowed=key=>row.rights?.[key]!==false;
      const disabled=!allowed('enabled'),readOnly=!allowed('control');
      const card=document.createElement('article');
      const title=document.createElement('h3'),detail=document.createElement('span'),tools=document.createElement('div');
      title.textContent=name;
      title.title=name+' · '+row.id.slice(0,8);
      const state=disabled?'已停用':row.connected?'已连接':online?'在线':'离线';
      const bits=[state];
      if(!disabled&&readOnly)bits.push('仅查看');
      if(!disabled&&returning(row)){
        bits.push(host&&!row.renewable?'固定期限':'心跳续期');
        if(host)detail.title='免验证码至 '+expiry.format(row.trustedUntil*1000);
      }
      detail.textContent=bits.join(' · ');
      detail.className='device-status'+(!disabled&&(online||row.connected)?' online':'');
      tools.className='tools';
      card.classList.toggle('priority',!!row.connected||!!row.request);
      function button(label,style,action,disabled=false){
        const node=document.createElement('button');
        node.textContent=label;node.className=style;node.onclick=action;
        node.disabled=busy||disabled;tools.append(node);
        return node;
      }
      if(!host&&!row.connected)button('连接','',()=>connect(row.id),disabled||!online||!canView);
      if(returning(row)||row.connected){
        const end=button('断开连接','light disconnect',()=>act('disconnect',row));
        end.title='停止心跳续期，下次连接需要验证码';
      }else if(host&&!disabled&&row.needsCode&&!row.request){
        button('查看验证码','light',()=>act('code',row),locked);
      }
      const remove=button('解除绑定','text forget',()=>{
        if(confirm('解除与「'+name+'」的绑定？再次连接需要重新配对。'))act('forget',row);
      });
      remove.title='解除绑定';
      remove.setAttribute('aria-label','解除绑定');
      remove.innerHTML='<svg class="icon" aria-hidden="true"><use href="#unlink"/></svg>';
      card.append(title,detail,tools);
      if(host&&!disabled&&row.request&&!trusted(row)&&!(row.verified&&allowed('unattended'))){
        const prompt=document.createElement('p');
        prompt.textContent=readOnly?'请求查看桌面。':'请求查看桌面并控制键鼠。';
        const reconnect=allowed('unattended');
        if(reconnect)prompt.textContent+='连接后 24 小时免验证码，心跳续期。';
        const clipboard=allowed('clipboard'), files=allowed('files');
        const grants=[clipboard&&'同步新复制的文本',files&&'传文件需确认'].filter(Boolean);
        if(grants.length)prompt.textContent+=grants.join('，')+'。';
        card.append(prompt);
        let sound;
        if(allowed('sound')){
          const label=document.createElement('label');
          label.className='policy-row share-sound';
          sound=document.createElement('input');
          sound.type='checkbox';
          sound.setAttribute('role','switch');
          sound.className='policy-switch';
          label.append('共享系统声音（不含麦克风）',sound);
          card.append(label);
        }
        button('拒绝','light',()=>act('decline',row));
        button('同意连接','',()=>act('accept',row,{reconnect,clipboard,files,sound:!!sound?.checked}),locked);
      }
      cards.push({card,row,name,available:!!online&&!disabled});
      list.append(card);
    }
    filter();
  }

  async function refresh(){
    if(!enabled||busy)return;
    const stamp=++version;
    clearTimeout(timer);
    try{
      const res=await fetch('devices',{cache:'no-store'});
      if(!res.ok)throw Error();
      const rows=await res.json();
      if(stamp!==version)return;
      if(!Array.isArray(rows))throw Error();
      const incoming=rows.find(row=>row.role==='host'&&row.request&&(trusted(row)||row.verified&&row.rights?.unattended));
      if(incoming&&!locked){
        if(dialog.open)dialog.close();
        await act(incoming.verified?'verified':'automatic',incoming);
        return;
      }
      if(JSON.stringify(rows)!==JSON.stringify(latest)||!list.childNodes.length){
        latest=rows;render();
      }
      $('device-error').textContent='';
    }catch{
      if(stamp===version){
        latest=latest.filter(trusted).map(row=>({...row,request:'',viewerOnline:false}));
        render();$('device-error').textContent='暂时无法获取设备状态，正在重试。';
      }
    }finally{
      if(enabled&&stamp===version)timer=setTimeout(refresh,6000);
    }
  }
  async function act(op,row,options={}){
    if(busy||!enabled)return;
    busy=true;++version;render();
    let message='';
    try{
      const res=await fetch('devices',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({op,id:row.id,request:row.request,options})});
      if(!res.ok)throw Error();
      if(op==='code')showCode(row,(await res.json()).code);
      if(['accept','automatic','verified'].includes(op))selectPage('share');
      await statusNow();
    }catch{message='操作未完成，请刷新设备后重试。';}
    finally{
      busy=false;
      render();
      if(op==='automatic'||op==='verified')timer=setTimeout(refresh,6000);else await refresh();
      if(message)$('device-error').textContent=message;
    }
  }
  function status(data){
    const next=!!(data.viewers||data.active||data.installed||data.downloading);
    const ok=!data.active&&!data.installed&&!data.downloading&&data.viewers<6;
    if(dialog.open&&(input.disabled?next:!ok))dialog.close();
    if(locked!==next||canView!==ok){locked=next;canView=ok;render();}
  }
  function available(ready){
    if(ready===enabled)return;
    enabled=ready;
    if(ready)refresh();
    else{
      if(dialog.open)dialog.close();
      ++version;clearTimeout(timer);
      latest=[];render();resetFilter();$('bind-state').textContent='';
    }
  }
  $('device-refresh').onclick=refresh;
  $('device-tab').onclick=()=>{selectPage('device');refresh();};
  return {status,available};
}
