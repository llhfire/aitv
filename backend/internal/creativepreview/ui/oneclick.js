(() => {
  'use strict';
  const $ = (id) => document.getElementById(id);
  const names = {'marketing-studio':'产品口播广告','drama-studio':'短剧创作','ad-reference':'参考广告创作','ad-skit':'搞笑带货小剧场','voice-only':'生成配音'};
  const states = {queued:'等待处理',running:'正在处理',completed:'已完成',ready:'已完成',submitting:'准备提交',failed:'失败',needs_attention:'待核对',submitted:'已记录提交结果',upstream_failed:'上游失败，待核对',recovery_requested:'已请求取回'};
  let owner = '', available = {}, scripts = new Map(), busy = false, uploadKey = '', uploading = false, pendingQuote = null, confirming = false, recoveringJob = '', recovering = false, showHidden = false;
  const notice = (text) => { $('notice').textContent = text; };
  async function api(path, options = {}) {
    if (!owner) throw new Error('请先登录');
    const headers = new Headers(options.headers || {}); headers.set('X-Creative-Workspace-Id', owner);
    const res = await fetch(path, {...options, headers, credentials:'same-origin', cache:'no-store'});
    if (!res.ok) { if (res.status === 402) throw new Error('积分不足，请联系运营人员'); if (res.status === 409) throw new Error('账号、报价或模型状态已变化，请核对任务记录并重新报价'); if (res.status === 503) throw new Error('制作服务暂未就绪，请联系运营人员'); if(res.status === 400) throw new Error('请检查素材、制作参数和模型配置'); throw new Error('请求结果未确认，请核对任务记录后重试'); }
    return res.json();
  }
  function updateForm() {
    const kind = $('kind').value, script = kind === 'drama-studio' || kind === 'ad-skit';
    $('script-fields').hidden = !script; $('generated-fields').hidden = !script;
    $('marketing-fields').hidden = kind !== 'marketing-studio'; $('reference-fields').hidden = kind !== 'ad-reference';
	$('standalone-voice-fields').hidden=kind!=='voice-only';$('product-fields').hidden=kind==='voice-only';
	const newReference = $('reference-mode-new').checked; $('reference-edit-fields').hidden=newReference; $('reference-new-fields').hidden=!newReference; $('reference-voice-fields').hidden=newReference; $('reference-duration').disabled=$('reference-auto').checked;
    const ready = available[kind] === true;
    $('availability').textContent = ready ? '可检查报价；实际所需模型和价格将在报价时核验。' : '当前不可用：制作服务尚未启用，或所需模型、价格尚未全部配置。';
    $('submit-job').disabled = !ready || busy; $('make-script').disabled = !ready || busy;
    const select = $('script-choice'), previous = select.value; select.replaceChildren(new Option('请先生成剧本', ''));
    for (const [id, entry] of scripts) if (entry.kind === kind) select.add(new Option(entry.label, id));
    if (scripts.has(previous) && scripts.get(previous).kind === kind) select.value = previous;
  }
  function addOptions(element, resources, kind, placeholder) {
    element.replaceChildren(); if (placeholder) element.add(new Option(placeholder,''));
    const labels = {image:'图片',video:'视频',audio:'音频'};
    for (const r of resources) if (r.kind === kind && r.status === 'ready' && /^[A-Za-z0-9_-]+$/.test(r.id)) element.add(new Option((labels[kind] || '素材') + ' · ' + r.id.slice(0,8),r.id));
  }
  async function loadResources() {
    const result = await api('/api/resources'); const resources = result?.data?.resources;
    if (!Array.isArray(resources)) throw new Error('素材库暂不可用');
    addOptions($('products'),resources,'image',''); addOptions($('existing-image'),resources,'image','生成首帧'); addOptions($('avatar'),resources,'image','不选择'); addOptions($('reference-video'),resources,'video','请选择视频'); addOptions($('reference-videos'),resources,'video',''); addOptions($('reference-audios'),resources,'audio','');
  }
  async function detail(id) {
    const [data, history] = await Promise.all([api('/api/oneclick/jobs/'+encodeURIComponent(id)),api('/api/oneclick/jobs/'+encodeURIComponent(id)+'/history')]);
    const job=data.job; $('detail').hidden=false; const elapsed = ['completed','failed'].includes(job.status) ? Math.max(0,Math.round((new Date(job.updatedAt)-new Date(job.createdAt))/1000)) : null; $('detail-summary').textContent=(names[job.kind]||'制作任务')+' · '+(states[job.status]||job.status)+' · 创建于 '+new Date(job.createdAt).toLocaleString('zh-CN')+(elapsed !== null && Number.isFinite(elapsed) ? ' · 任务总用时（含排队）'+elapsed+' 秒' : '')+(job.error ? ' · '+job.error : '');
    $('recover-job').hidden=job.status!=='needs_attention'||available[job.kind]!==true;$('recover-job').dataset.jobId=job.id;
    const result=$('result'); result.replaceChildren();
    if (data.result?.script) {const p=document.createElement('p');p.textContent='生成的剧本';const pre=document.createElement('pre');const code=document.createElement('code');code.textContent=JSON.stringify(data.result.script,null,2);pre.append(code);result.append(p,pre);}
    if (data.result?.videoResourceId && /^[A-Za-z0-9_-]+$/.test(data.result.videoResourceId)) {const link=document.createElement('a');link.href='/api/resources/'+encodeURIComponent(data.result.videoResourceId)+'/file';link.textContent='查看生成的视频';result.append(link);}
    if (data.result?.audioResourceId && /^[A-Za-z0-9_-]+$/.test(data.result.audioResourceId)) {const link=document.createElement('a');link.href='/api/resources/'+encodeURIComponent(data.result.audioResourceId)+'/file';link.textContent='查看生成的配音';result.append(link);}
    const stepHistory=$('step-history');stepHistory.replaceChildren();for(const step of history.steps||[]){const li=document.createElement('li');let text=(step.name||'阶段')+' · '+(states[step.status]||step.status)+' · 开始 '+new Date(step.startedAt).toLocaleString('zh-CN');if(step.submissionRecordedAt)text+=' · 提交结果记录 '+new Date(step.submissionRecordedAt).toLocaleString('zh-CN');if(step.finishedAt)text+=' · 结束 '+new Date(step.finishedAt).toLocaleString('zh-CN');if(Number.isSafeInteger(step.elapsedMillis)&&step.elapsedMillis>=0)text+=' · 阶段耗时 '+(step.elapsedMillis/1000).toFixed(1)+' 秒';li.textContent=text;stepHistory.append(li)}if(!stepHistory.children.length){const li=document.createElement('li');li.textContent='暂无阶段记录';stepHistory.append(li)}
    const events=$('events');events.replaceChildren();for(const event of history.events||[]){const li=document.createElement('li');li.textContent=(event.stage||'任务')+' · '+(states[event.status]||event.status)+' · '+new Date(event.createdAt).toLocaleString('zh-CN')+(event.message?' · '+event.message:'');events.append(li)}if(!events.children.length){const li=document.createElement('li');li.textContent='暂无历史记录';events.append(li)}
  }
  async function loadJobs() {
    const data=await api('/api/oneclick/jobs');const active=Array.isArray(data.jobs)?data.jobs:[];const hidden=showHidden?await api('/api/oneclick/jobs/hidden'):null;const jobs=showHidden?(Array.isArray(hidden.jobs)?hidden.jobs:[]):active;const list=$('jobs');list.replaceChildren();scripts=new Map();
    for(const job of jobs){const isHidden=showHidden;const li=document.createElement('li');const button=document.createElement('button');button.type='button';button.textContent=(names[job.kind]||'制作任务')+' · '+(states[job.status]||job.status);button.addEventListener('click',()=>detail(job.id).catch((e)=>notice(e.message)));li.append(button);const stamp=document.createElement('p');stamp.textContent='创建于 '+new Date(job.createdAt).toLocaleString('zh-CN');li.append(stamp);if(isHidden||['completed','failed'].includes(job.status)){const action=document.createElement('button');action.type='button';action.textContent=isHidden?'恢复任务':'隐藏任务';action.setAttribute('aria-label',action.textContent+'：'+(names[job.kind]||'制作任务')+'，'+stamp.textContent);action.addEventListener('click',async()=>{action.disabled=true;try{await api('/api/oneclick/jobs/'+encodeURIComponent(job.id)+(isHidden?'/restore':'/hide'),{method:'POST'});$('detail').hidden=true;await loadJobs();$('toggle-hidden').focus();notice(isHidden?'任务已恢复。':'任务已隐藏，可在已隐藏任务中恢复。')}catch(e){notice(e.message);action.disabled=false}});li.append(action)}list.append(li)}
    if(!jobs.length){const li=document.createElement('li');li.textContent=showHidden?'暂无已隐藏任务':'暂无任务';list.append(li)}
    for(const job of active.filter((j)=>j.status==='completed'&&(j.kind==='drama-studio'||j.kind==='ad-skit')).slice(0,20)){try{const d=await api('/api/oneclick/jobs/'+encodeURIComponent(job.id));if(d.result?.script)scripts.set(job.id,{kind:job.kind,value:d.result.script,label:'剧本 · '+new Date(job.createdAt).toLocaleString('zh-CN')})}catch{/* 单条失败不影响任务列表 */}}
    updateForm();
  }
  function selectedProducts(){return Array.from($('products').selectedOptions).map((o)=>o.value).filter(Boolean)}
  const stages = {image_generate:'生成图片',image_edit:'编辑图片',video_generate:'生成视频',video_edit:'编辑视频',motion_transfer:'动作迁移',general_text:'撰写文本',voice_generate:'生成配音',voice_transcribe:'语音转写',lip_sync:'口型同步',local_compose:'合成视频',drama_draft:'编写短剧',drama_review:'审核短剧',drama_rewrite:'修改短剧',skit_draft:'编写小剧场',skit_review:'审核小剧场'};
  function pendingKey(){ return 'creative-pending-quote:'+owner; }
  function savePending(id){ try { if(id) sessionStorage.setItem(pendingKey(),id); else sessionStorage.removeItem(pendingKey()); } catch { /* 不影响任务提交；刷新后可通过任务记录核对 */ } }
  function showQuote(data, recovering = false){
    const quote=data?.quote, lines=data?.lines;
    if(!quote || !/^[A-Za-z0-9_-]+$/.test(quote.id) || !Number.isSafeInteger(quote.total) || quote.total<0 || !Array.isArray(lines)) throw new Error('报价数据无效，请稍后重试');
    pendingQuote=quote;
    $('quote-total').textContent='最高预留：'+quote.total+' 积分';
    $('quote-expiry').textContent='报价有效期至 '+new Date(quote.expiresAt).toLocaleString('zh-CN');
    const list=$('quote-lines');list.replaceChildren();
    for(const line of lines){const li=document.createElement('li');li.textContent=(stages[line.stage]||'制作步骤')+' · '+line.price+' 积分';list.append(li)}
    $('quote-status').textContent=recovering?'上次确认结果尚未核实。请点击“取回提交结果”，系统会使用原报价查询，避免重复创建。':'';
    $('quote-confirm').textContent=recovering?'取回提交结果':'确认并开始制作';
    $('quote-dialog').showModal();
  }
  async function submit(kind,input){
    if(available[kind]!==true)throw new Error('制作服务暂未就绪，请联系运营人员');
    if(busy)return;
    busy=true;updateForm();try{const data=await api('/api/oneclick/jobs/quotes',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({kind,input})});showQuote(data)}finally{busy=false;updateForm()}
  }
  $('quote-dialog').addEventListener('cancel',(event)=>{if(confirming)event.preventDefault()});
  $('quote-dialog').addEventListener('close',()=>{pendingQuote=null});
  $('quote-confirm').addEventListener('click',async()=>{
    if(confirming||!pendingQuote)return;const id=pendingQuote.id;confirming=true;$('quote-confirm').disabled=true;$('quote-cancel').disabled=true;$('quote-status').textContent='正在确认，请稍候。';savePending(id);
    try{await api('/api/oneclick/jobs/quotes/'+encodeURIComponent(id)+'/confirm',{method:'POST'});savePending('');$('quote-dialog').close();notice('任务已提交，可在任务记录中查看。');try{await loadJobs()}catch{notice('任务已提交，但记录刷新失败，请稍后刷新。')}}
    catch(e){$('quote-status').textContent=e.message+'。可重试同一报价；请勿重新创建任务。';$('quote-confirm').textContent='重试确认'}
    finally{confirming=false;$('quote-confirm').disabled=false;$('quote-cancel').disabled=false}
  });
  $('recover-job').addEventListener('click',()=>{recoveringJob=$('recover-job').dataset.jobId||'';$('recover-status').textContent='';$('recover-dialog').showModal()});
  $('recover-dialog').addEventListener('cancel',(event)=>{if(recovering)event.preventDefault()});
  $('recover-confirm').addEventListener('click',async()=>{
    if(recovering||!recoveringJob)return;const id=recoveringJob;recovering=true;$('recover-confirm').disabled=true;$('recover-cancel').disabled=true;$('recover-status').textContent='正在提交恢复请求。';
    try{await api('/api/oneclick/jobs/'+encodeURIComponent(id)+'/recover',{method:'POST'});$('recover-dialog').close();notice('已请求取回，可在任务记录中查看。');try{await loadJobs();await detail(id)}catch{notice('已请求取回，但记录刷新失败，请稍后刷新。')}}
    catch(e){$('recover-status').textContent=e.message+'。请刷新任务状态，必要时联系运营。'}
    finally{recovering=false;$('recover-confirm').disabled=false;$('recover-cancel').disabled=false}
  });
  $('kind').addEventListener('change',updateForm);
  $('reference-mode-edit').addEventListener('change',updateForm); $('reference-mode-new').addEventListener('change',updateForm); $('reference-auto').addEventListener('change',updateForm);
  $('make-script').addEventListener('click',()=>{const text=$('topic').value.trim(),kind=$('kind').value;if(!text){$('topic').focus();notice('请填写主题或产品介绍。');return}const input={mode:'script',text,style:$('style').value.trim(),productRefs:selectedProducts()};const segments=$('segments').value;if(kind==='drama-studio'&&segments)input.segments=Number(segments);submit(kind,input).catch((e)=>notice(e.message))});
  $('create-form').addEventListener('submit',(event)=>{event.preventDefault();const kind=$('kind').value, products=selectedProducts();if(products.length>4){notice('最多选择 4 张产品图片。');return}let input;
    if(kind==='voice-only'){const text=$('standalone-voice-text').value.trim();if(!text){$('standalone-voice-text').focus();notice('请填写配音台词。');return}input={text}}
    else if(kind==='drama-studio'||kind==='ad-skit'){const chosen=scripts.get($('script-choice').value);if(!chosen||chosen.kind!==kind){notice('请先生成并选择已完成的剧本。');return}input=kind==='drama-studio'?{script:chosen.value,productRefs:products,operation:'all',ratio:'9:16',resolution:'720p'}:{plan:chosen.value,productRefs:products}}
    else if(kind==='marketing-studio'){const videoPrompt=$('video-prompt').value.trim(),promptOverride=$('image-prompt').value.trim(),existingImage=$('existing-image').value;if(!videoPrompt||(!existingImage&&!promptOverride)){notice('请填写视频内容，并选择首帧或填写首帧要求。');return}input={videoPrompt,promptOverride,existingImage,productRefs:products,plan:{ratio:'9:16'},resolution:'720p',duration:8}}
    else{const avatarRef=$('avatar').value,productNote=$('product-note').value.trim();if(products.length+(avatarRef?1:0)>4){notice('人物图片和产品图片合计最多 4 张。');return}if($('reference-mode-new').checked){const referenceVideos=Array.from($('reference-videos').selectedOptions).map((o)=>o.value);const duration=$('reference-auto').checked?-1:Number($('reference-duration').value);if(referenceVideos.length<1||referenceVideos.length>5){$('reference-videos').focus();notice('请选择 1 至 5 个参考视频。');return}if(duration!==-1&&(!Number.isInteger(duration)||duration<4||duration>30)){$('reference-duration').focus();notice('新片时长须为 4 至 30 的整数秒。');return}if(!productNote){$('product-note').focus();notice('请描述参考内容和新片内容。');return}input={referenceMode:'reference',referenceVideos,avatarRef,productRefs:products,productNote,duration,ratio:$('reference-ratio').value}}else{const referenceVideo=$('reference-video').value,newVoice=$('new-voice').checked,audioRefs=Array.from($('reference-audios').selectedOptions).map((o)=>o.value).filter(Boolean);if(!referenceVideo){$('reference-video').focus();notice('请选择需要编辑的原视频。');return}if(audioRefs.length>4){$('reference-audios').focus();notice('参考音频最多选择 4 段。');return}if(!productNote){$('product-note').focus();notice('请填写明确的编辑指令，说明要修改的目标和保留内容。');return}input={referenceMode:'edit',referenceVideo,avatarRef,productRefs:products,audioRefs,newVoice,voiceText:$('voice-text').value.trim(),productNote}}}
    submit(kind,input).catch((e)=>notice(e.message))});
  $('media-file').addEventListener('change',()=>{ uploadKey = ''; });
  $('upload-form').addEventListener('submit',async(event)=>{
    event.preventDefault(); if(uploading)return; const file=$('media-file').files[0];if(!file)return;
    const kind=file.type.startsWith('image/')?'image':file.type.startsWith('video/')?'video':file.type.startsWith('audio/')?'audio':'';
    if(!kind){notice('请选择支持的图片、视频或音频。');return}
    if(!globalThis.crypto?.randomUUID){notice('当前环境不支持安全上传。');return}
    if(!uploadKey)uploadKey=crypto.randomUUID();
    const data=new FormData();data.set('kind',kind);data.set('file',file);
    uploading=true;$('media-file').disabled=true;
    try { await api('/api/resources',{method:'POST',headers:{'X-Idempotency-Key':uploadKey},body:data}); uploadKey='';$('upload-form').reset();notice('素材已上传。');try { await loadResources(); } catch { notice('素材已上传，但素材列表刷新失败，请稍后刷新页面。'); } }
    catch { notice('上传结果暂未确认，可保留当前文件并重试；重新选择文件前请先在素材库核对。'); }
    finally { uploading=false;$('media-file').disabled=false; }
  });
  $('refresh').addEventListener('click',()=>loadJobs().catch((e)=>notice(e.message)));
  $('toggle-hidden').addEventListener('click',async()=>{const next=!showHidden;showHidden=next;$('toggle-hidden').setAttribute('aria-pressed',String(next));$('toggle-hidden').textContent=next?'返回任务记录':'查看已隐藏任务';$('detail').hidden=true;try{await loadJobs()}catch(e){notice(e.message)}});
  fetch('/api/workspace/bootstrap',{credentials:'same-origin',cache:'no-store'}).then(async(res)=>{if(!res.ok)throw new Error('请先登录');const d=await res.json();if(!d.data?.authenticated||!d.data?.user?.id||d.data.workspace?.id!==d.data.user.id)throw new Error('工作区身份无法验证');owner=d.data.user.id;const results=await Promise.allSettled([api('/api/oneclick/jobs/capabilities'),loadResources(),loadJobs()]);if(results[0].status==='fulfilled')available=results[0].value.available||{};if(results.some((result)=>result.status==='rejected'))notice('部分服务暂不可用，素材上传仍可尝试。');updateForm();let saved='';try{saved=sessionStorage.getItem(pendingKey())||''}catch{}if(/^[A-Za-z0-9_-]+$/.test(saved)){try{showQuote(await api('/api/oneclick/jobs/quotes/'+encodeURIComponent(saved)),true)}catch{notice('上次提交结果尚未核实，请查看任务记录并联系运营。')}}}).catch((e)=>{notice(e.message);updateForm()});
})();
