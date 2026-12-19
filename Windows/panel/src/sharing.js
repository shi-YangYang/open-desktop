import { $, takeDeviceName } from './dom'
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
  $('scan-display').onclick=async()=>{
    const select=$('virtual-display'),hint=$('virtual-hint');
    $('scan-display').disabled=true;
    select.replaceChildren(new Option('显示器与窗口',''));
    try{
      const response=await fetch('virtual');
      if(!response.ok)throw Error();
      const rows=await response.json();
      for(const row of rows)select.add(new Option('仅 '+row.label+(row.active?'':'（临时启用）'),row.id));
      hint.textContent=rows.length?'临时启用的虚拟屏会在断开时尝试恢复；不改变已启用的屏幕。':'未检测到独立虚拟屏。请先安装已签名的虚拟显示驱动，并在系统显示设置中选择扩展显示。';
    }catch{hint.textContent='无法读取系统显示配置，请检查驱动。';}
    finally{$('scan-display').disabled=false;}
  };
  $('pair').onsubmit=event=>{
    event.preventDefault();
    if($('allow-privacy').checked&&!confirm('确认本次启用隐私屏？配对后按 Ctrl + Shift + F11 断开恢复。请先记住快捷键。'))return;
    const body=JSON.stringify({server:$('address').value,key:$('secret').value,bindName:takeDeviceName('host'),options:{clipboard:$('allow-clipboard').checked,files:$('allow-files').checked,sound:$('allow-sound').checked,privacy:$('allow-privacy').checked,virtual:$('virtual-display').value}});
    $('secret').value='';
    $('virtual-display').value='';
    $('allow-clipboard').checked=$('allow-files').checked=$('allow-sound').checked=$('allow-privacy').checked=false;
    changeShare('start',body);
  };
  for(const op of ['sound-stop','clip-stop','stop'])$(op).onclick=()=>changeShare(op);
  $('copy').onclick=async()=>{if(!invitation||Date.now()>=invitationUntil){clearInvite();return;}
    try{await navigator.clipboard.writeText(invitation);$('copy').textContent='已复制';}
    catch{message('无法复制，请在控制端扫码配对。');}};
  window.addEventListener('pagehide',()=>navigator.sendBeacon('stop',''));

  function status(data,started){
    $('state').toggleAttribute('data-live',data.active);
    $('state').textContent = (data.trusted?'已授权无人值守 · ':'')+data.status;
    $('stop').textContent=data.trusted?'停止共享并撤销无人值守授权':'停止共享';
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
    $('secret').value='';
    hostTools('');
    clearInvite();
    message('');
  }
  return {changeShare,status,clear,clearInvite};
}
