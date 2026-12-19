import { $ } from './dom'
import { setupHostTools } from './transfer'

export function setupSharing(statusNow,message){
  const hostTools=setupHostTools();
  let invitation='';
  let invitationUntil=0, countdown;
  function clearInvite(){
    clearInterval(countdown);
    invitation='';
    invitationUntil=0;
    $('invite').hidden=true;
    $('remaining').textContent='';
    $('qr').removeAttribute('src');
    $('copy').textContent='复制配对链接';
  }
  function tickInvite(){
    const left=Math.ceil((invitationUntil-Date.now())/1000);
    if(left<=0){
      clearInvite();
      $('state').textContent='配对码已失效，正在确认连接…';
      return;
    }
    const digits=n=>String(n).padStart(2,'0');
    $('remaining').toggleAttribute('data-short',left<=30);
    $('remaining').textContent='剩余 '+digits(Math.floor(left/60))+':'+digits(left%60);
  }
  function showInvite(data,started){
    if(!data.link||!(data.seconds>0)){clearInvite();return;}
    const until=started+data.seconds*1000;
    if(invitation!==data.link){
      clearInvite();
      invitation=data.link;
      invitationUntil=until;
      $('invite').hidden=false;
      if(data.qr)$('qr').src=data.qr;
      $('qr').hidden=!data.qr;
      countdown=setInterval(tickInvite,1000);
    }else invitationUntil=Math.min(invitationUntil,until);
    tickInvite();
  }
  async function changeShare(op,body){
    const button=$(op);
    if(button.disabled)return;
    button.disabled=true;
    message('');
    try{
      const response=await fetch(op,{method:'POST',headers:{'Content-Type':'application/json'},body});
      // A rejected key or invalid server is explained in the next status.
      if(!response.ok&&!(op==='start'&&response.status===400))throw Error();
    }catch{
      message(op==='start'?'未能确认开启共享，请查看当前状态。':op==='stop'?'未能确认停止共享，请重试或关闭程序。':'授权未能撤销，请重试或停止共享。');
    }finally{
      await statusNow();
      button.disabled=false;
    }
  }
  const display=$('virtual-display');
  const scope=$('share-range');
  const hint=$('virtual-hint');
  const defaultHint=hint.textContent;
  let scan;
  display.onchange=()=>{
    scope.hidden=!display.value;
    scope.textContent=display.value?'仅共享：'+display.selectedOptions[0].textContent:'';
  };
  $('settings-tab').addEventListener('click',async()=>{
    scan?.abort();
    const request=scan=new AbortController();
    try{
      const response=await fetch('virtual',{signal:request.signal});
      if(!response.ok)throw Error();
      const rows=await response.json();
      if(request.signal.aborted)return;
      const last=display.value;
      const options=rows.map(row=>new Option(row.label+(row.active?'':'（临时启用）'),row.id));
      // A missing virtual display must not silently broaden capture to the desktop.
      if(last&&!rows.some(row=>row.id===last))options.push(new Option('已选虚拟屏不可用',last));
      display.replaceChildren(new Option('显示器与窗口',''),...options);
      display.value=last;
      display.onchange();
      hint.textContent=rows.length||last?defaultHint:'未检测到虚拟屏。安装虚拟显示驱动后，可在这里选择独立屏幕。';
    }catch{if(!request.signal.aborted)hint.textContent='无法读取显示配置，请检查驱动后重新打开设置。';}
  });
  const single=$('single-share');
  single.onchange=()=>{
    $('start').textContent=single.checked?'开启共享':'共享并绑定';
    $('binding-note').hidden=single.checked;
    $('single-note').hidden=!single.checked;
  };
  $('pair').onsubmit=event=>{
    event.preventDefault();
    const body=JSON.stringify({
      server:$('address').value,
      key:$('secret').value,
      bindName:single.checked?'':$('host-name').value.trim()||'Windows 电脑',
      options:{reconnect:!single.checked,clipboard:true,files:true,sound:$('allow-sound').checked,virtual:display.value}
    });
    event.currentTarget.reset();
    changeShare('start',body);
  };
  for(const op of ['sound-stop','clip-stop','stop'])$(op).onclick=()=>changeShare(op);
  $('copy').onclick=async()=>{if(!invitation||Date.now()>=invitationUntil){clearInvite();return;}
    try{await navigator.clipboard.writeText(invitation);$('copy').textContent='已复制';}
    catch{message('无法复制，请在控制端扫码配对。');}};
  window.addEventListener('pagehide',()=>navigator.sendBeacon('stop',''));

  function status(data,started){
    $('state').toggleAttribute('data-live',data.active);
    $('state').textContent = data.status;
    $('stop').textContent='停止共享';
    $('pair').hidden = data.active || !!data.installed;
    if(data.installed) {
      $('state').textContent='已更新至 v'+data.installed+'，请关闭程序并重新打开。';
    }
    $('active').hidden = !data.active;
    $('sound-stop').hidden=!data.sound;
    $('sound-stop').textContent=data.playing?'正在共享系统声音 · 立即关闭':'撤销系统声音授权';
    $('clip-stop').hidden=!data.clipboard;
    hostTools(data.side);
    showInvite(data,started);
  }
  function clear(){
    // Draft sharing permissions belong to the current account only.
    $('pair').reset();
    $('address').value='';
    $('host-name').value='';
    single.checked=false;
    single.onchange();
    scan?.abort();
    display.replaceChildren(new Option('显示器与窗口',''));
    display.onchange();
    hint.textContent=defaultHint;
    hostTools('');
    clearInvite();
    message('');
  }
  return {changeShare,status,clear,clearInvite};
}
