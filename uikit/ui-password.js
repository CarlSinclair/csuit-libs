(function(){
'use strict';

var SPECIALS="!@#$%^&*()-=_+[]{}|;:'\",.<>/?`~";

function closest(el,selector){return el&&el.closest?el.closest(selector):null;}
function hasSpecial(s){for(var i=0;i<s.length;i++){if(SPECIALS.indexOf(s.charAt(i))!==-1)return true;}return false;}
function evaluate(v){return{min:v.length>=8,upper:/[A-Z]/.test(v),lower:/[a-z]/.test(v),digit:/[0-9]/.test(v),special:hasSpecial(v)};}
function allRulesPassing(res){for(var k in res){if(!res[k])return false;}return true;}

function setUseHref(el,icon){
  if(!el)return;
  var use=el.querySelector('use');
  if(!use)return;
  var href=use.getAttribute('href')||use.getAttribute('xlink:href')||'';
  if(!href)return;
  use.setAttribute('href',href.replace(/fa-[a-z0-9-]+$/i,'fa-'+icon));
}

function showBlock(el){
  if(!el)return;
  el.classList.remove('hidden','removing','is-flex');
}

function showFlex(el){
  if(!el)return;
  el.classList.remove('hidden','removing');
  el.classList.add('is-flex');
}

function hide(el){
  if(!el)return;
  el.classList.add('hidden');
  el.classList.remove('removing','is-flex');
  el.classList.add('hidden');
}

function setSubmit(form,enabled){
  var btns=form.querySelectorAll('button[type="submit"],input[type="submit"]');
  for(var i=0;i<btns.length;i++){
    btns[i].disabled=!enabled;
    btns[i].classList.toggle('is-disabled',!enabled);
  }
}

function ensureStrongMessage(feedback){
  var existing=feedback.querySelector('.strong-msg');
  if(existing)return existing;

  var text=feedback.getAttribute('data-strong-message')||'';
  var div=document.createElement('div');
  div.className='strong-msg text-success mt-5 flex items-center gap-5';
  div.setAttribute('aria-live','polite');
  div.innerHTML='<svg class="icon is-fffa25"><use href="/static/ui/ui-icons.svg#fa-check-circle"></use></svg><strong></strong>';
  var strong=div.querySelector('strong');
  if(strong)strong.textContent=text;
  feedback.appendChild(div);
  return div;
}

function removeStrongMessage(feedback){
  var msgs=feedback.querySelectorAll('.strong-msg');
  for(var i=0;i<msgs.length;i++)msgs[i].parentNode.removeChild(msgs[i]);
}

function updatePasswordForm(form){
  if(!form)return;
  var newPwd=form.querySelector('input[name="new_password"],input[data-validate-strength]');
  var confPwd=form.querySelector('input[name="new_password_confirm"],input[name="password_confirm"],input[name="confirm_password"]');
  var feedback=form.querySelector('.password-feedback');
  if(!newPwd||!feedback)return;

  var val=newPwd.value||'';
  var conf=confPwd?confPwd.value||'':'';
  var active=val!=='';
  var res=evaluate(val);
  var strong=active&&allRulesPassing(res);
  var match=active&&(!confPwd||val===conf);
  var titleEl=feedback.querySelector('#pw-feedback-title');
  var rules=feedback.querySelectorAll('[data-rule]');
  var matchMsg=form.querySelector('.confirm-feedback .match');
  var mismatchMsg=form.querySelector('.confirm-feedback .mismatch');

  if(active)showBlock(feedback);else hide(feedback);

  for(var i=0;i<rules.length;i++){
    var rule=rules[i];
    var key=rule.getAttribute('data-rule')||'';
    var ok=!!res[key];
    rule.classList.toggle('text-success',ok);
    rule.classList.toggle('text-error',!ok);
    setUseHref(rule,ok?'check-circle':'x-circle');
    if(active&&!strong)showFlex(rule);else hide(rule);
  }

  if(strong){
    if(titleEl){var strongTitle=feedback.getAttribute('data-title-strong');if(strongTitle)titleEl.textContent=strongTitle;}
    showFlex(ensureStrongMessage(feedback));
  }else{
    if(titleEl){var weakTitle=feedback.getAttribute('data-title-weak');if(weakTitle)titleEl.textContent=weakTitle;}
    removeStrongMessage(feedback);
  }

  if(!conf){
    hide(matchMsg);
    hide(mismatchMsg);
  }else if(match){
    showFlex(matchMsg);
    hide(mismatchMsg);
  }else{
    hide(matchMsg);
    showFlex(mismatchMsg);
  }

  setSubmit(form,strong&&match);
}

function bindPasswordForms(root){
  root=root||document;
  var inputs=root.querySelectorAll('input[name="new_password"],input[data-validate-strength]');
  for(var i=0;i<inputs.length;i++){
    var form=inputs[i].form||closest(inputs[i],'form');
    if(!form)continue;

    var feedback=form.querySelector('.password-feedback');
    if(feedback){
      var staticStrong=feedback.querySelector('.strong-msg');
      if(staticStrong&&!feedback.getAttribute('data-strong-message')){
        feedback.setAttribute('data-strong-message',staticStrong.textContent.replace(/\s+/g,' ').trim());
      }
      removeStrongMessage(feedback);
    }

    if(!form.dataset.boundPasswordStrength){
      form.dataset.boundPasswordStrength='1';
      form.addEventListener('input',function(e){
        if(e.target&&e.target.matches&&e.target.matches('input[name="new_password"],input[data-validate-strength],input[name="new_password_confirm"],input[name="password_confirm"],input[name="confirm_password"]'))updatePasswordForm(e.currentTarget);
      });
      form.addEventListener('focusin',function(e){
        if(e.target&&e.target.matches&&e.target.matches('input[name="new_password"],input[data-validate-strength],input[name="new_password_confirm"],input[name="password_confirm"],input[name="confirm_password"]'))updatePasswordForm(e.currentTarget);
      });
      form.addEventListener('submit',function(e){
        updatePasswordForm(e.currentTarget);
        var newPwd=e.currentTarget.querySelector('input[name="new_password"],input[data-validate-strength]');
        var confPwd=e.currentTarget.querySelector('input[name="new_password_confirm"],input[name="password_confirm"],input[name="confirm_password"]');
        var ok=allRulesPassing(evaluate(newPwd?newPwd.value||'':''));
        var match=!!(newPwd&&newPwd.value!==''&&(!confPwd||newPwd.value===confPwd.value));
        if(!(ok&&match)){
          e.preventDefault();
          if(newPwd&&(!ok||!confPwd))newPwd.focus();else if(confPwd)confPwd.focus();
        }
      },true);
    }
    updatePasswordForm(form);
  }
}

function bindPasswordToggleDelegation(){
  if(document.documentElement.dataset.boundPasswordToggles)return;
  document.documentElement.dataset.boundPasswordToggles='1';
  document.addEventListener('click',function(e){
    var btn=e.target&&closest(e.target,'.password-toggle');
    if(!btn)return;
    e.preventDefault();
    e.stopPropagation();
    var wrap=closest(btn,'.input-group')||closest(btn,'.input-row')||closest(btn,'.pass-wrapper')||btn.parentElement;
    var input=wrap?wrap.querySelector('input[type="password"],input[type="text"]'):null;
    if(!input)return;
    var visible=input.type==='password';
    input.type=visible?'text':'password';
    btn.setAttribute('aria-pressed',visible?'true':'false');
    setUseHref(btn,visible?'eye':'eye-slash');
  },true);
}

function init(){
  bindPasswordToggleDelegation();
  bindPasswordForms(document);
}

if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',init);else init();
['ui:page'].forEach(function(n){document.addEventListener(n,init);});
})();

(function(){
'use strict';

var supportsTextSecurity = (function(){
  try{
    return (window.CSS && CSS.supports && (CSS.supports('-webkit-text-security','disc') || CSS.supports('text-security','disc'))) || false;
  }catch(e){ return false; }
})();

function setSecretToggleIcon(btn,revealed){
  var use=btn.querySelector('use');
  if(!use)return;
  var href=use.getAttribute('href')||use.getAttribute('xlink:href')||'';
  if(!href)return;
  use.setAttribute('href',href.replace(/fa-eye(-slash)?$/i,revealed?'fa-eye-slash':'fa-eye'));
}

function initSecretMaskFallback(root){
  if(supportsTextSecurity)return;
  (root||document).querySelectorAll('input.secret-masked[type="text"]').forEach(function(input){
    input.type='password';
    input.dataset.secretMaskFallback='1';
  });
}

function bindSecretRevealDelegation(){
  if(document.documentElement.dataset.boundSecretRevealToggles)return;
  document.documentElement.dataset.boundSecretRevealToggles='1';
  document.addEventListener('click',function(e){
    var btn=e.target&&e.target.closest?e.target.closest('.secret-reveal-toggle'):null;
    if(!btn)return;
    e.preventDefault();
    e.stopPropagation();
    var wrap=btn.closest('.input-group')||btn.closest('.pass-wrapper')||btn.parentElement;

    var input=wrap?wrap.querySelector('input[data-secret-mask-fallback="1"], input[data-secret-track="1"]'):null;
    if(!input)return;
    if(input.dataset.secretMaskFallback){
      var isHidden=input.type==='password';
      input.type=isHidden?'text':'password';
      btn.setAttribute('aria-pressed',isHidden?'true':'false');
      setSecretToggleIcon(btn,isHidden);
      return;
    }
    var wasMasked=input.classList.contains('secret-masked');
    input.classList.toggle('secret-masked',!wasMasked);
    btn.setAttribute('aria-pressed',wasMasked?'true':'false');
    setSecretToggleIcon(btn,wasMasked);
  },true);
}
function init(){
  initSecretMaskFallback(document);
  bindSecretRevealDelegation();
}
if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',init);else init();
['ui:page'].forEach(function(n){document.addEventListener(n,function(){initSecretMaskFallback(document);});});
})();

(function(){
'use strict';
function bindSecretChangeTracking(){
  if(document.documentElement.dataset.boundSecretChangeTracking)return;
  document.documentElement.dataset.boundSecretChangeTracking='1';
  document.addEventListener('submit',function(e){
    var form=e.target;
    if(!form||!form.querySelectorAll)return;
    var fields=form.querySelectorAll('[data-secret-track]');
    for(var i=0;i<fields.length;i++){
      var el=fields[i];
      if(el.value===el.defaultValue) el.disabled=true;
    }
  },true);
}
if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',bindSecretChangeTracking);else bindSecretChangeTracking();
})();
