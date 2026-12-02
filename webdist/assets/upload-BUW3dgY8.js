import{A as b,y as o,aF as M,al as g,d as R,b8 as $,E as x,m as p,c as m,I as h,K as a,a as z,J as u,e as T,b9 as V,h as B,at as P,L as H,N as L,j as v,T as N,r as A,ba as E,bb as j,R as I}from"./index-DfAlrEiJ.js";import{h as O}from"./format-BGPlvT0o.js";import{c as n}from"./_plugin-vue_export-helper-BO4Im8TT.js";var W=b([b("@keyframes spin-rotate",`
 from {
 transform: rotate(0);
 }
 to {
 transform: rotate(360deg);
 }
 `),o("spin-container",`
 position: relative;
 `,[o("spin-body",`
 position: absolute;
 top: 50%;
 left: 50%;
 transform: translateX(-50%) translateY(-50%);
 `,[M()])]),o("spin-body",`
 display: inline-flex;
 align-items: center;
 justify-content: center;
 flex-direction: column;
 `),o("spin",`
 display: inline-flex;
 height: var(--n-size);
 width: var(--n-size);
 font-size: var(--n-size);
 color: var(--n-color);
 `,[g("rotate",`
 animation: spin-rotate 2s linear infinite;
 `)]),o("spin-description",`
 display: inline-block;
 font-size: var(--n-font-size);
 color: var(--n-text-color);
 transition: color .3s var(--n-bezier);
 margin-top: 8px;
 `),o("spin-content",`
 opacity: 1;
 transition: opacity .3s var(--n-bezier);
 pointer-events: all;
 `,[g("spinning",`
 user-select: none;
 -webkit-user-select: none;
 pointer-events: none;
 opacity: var(--n-opacity-spinning);
 `)])]);const _={small:20,medium:18,large:16},F={...x.props,contentClass:String,contentStyle:[Object,String],description:String,size:{type:[String,Number],default:"medium"},show:{type:Boolean,default:!0},rotate:{type:Boolean,default:!0},spinning:{type:Boolean,validator:()=>!0,default:void 0},delay:Number,...$,strokeWidth:Number};var U=R({name:"Spin",props:F,slots:Object,setup(e){const{mergedClsPrefixRef:t,inlineThemeDisabled:r}=H(e),y=x("Spin","-spin",W,E,e,t),l=v(()=>{const{size:s}=e,{common:{cubicBezierEaseInOut:i},self:d}=y.value,{opacitySpinning:C,color:S,textColor:w}=d;return{"--n-bezier":i,"--n-opacity-spinning":C,"--n-size":typeof s=="number"?j(s):d[I("size",s)],"--n-color":S,"--n-text-color":w}}),c=r?L("spin",v(()=>{const{size:s}=e;return typeof s=="number"?String(s):s[0]}),l,e):void 0,k=O(e,["spinning","show"]),f=A(!1);return N(s=>{let i;if(k.value){const{delay:d}=e;if(d){i=window.setTimeout(()=>{f.value=!0},d),s(()=>{clearTimeout(i)});return}}f.value=k.value}),{mergedClsPrefix:t,active:f,mergedStrokeWidth:v(()=>{const{strokeWidth:s}=e;if(s!==void 0)return s;const{size:i}=e;return _[typeof i=="number"?"medium":i]}),cssVars:r?void 0:l,themeClass:c?.themeClass,onRender:c?.onRender}},render(){const{$slots:e,mergedClsPrefix:t,description:r}=this,y=e.icon&&this.rotate,l=(r||e.description)&&(p(),m("div",{class:a(`${t}-spin-description`)},[h(()=>r||e.description?.())],2)),c=e.icon?(p(),m("div",{key:1,class:a([`${t}-spin-body`,this.themeClass])},[z("div",{class:a([`${t}-spin`,y&&`${t}-spin--rotate`]),style:u(e.default?"":this.cssVars)},[h(()=>e.icon())],6),h(()=>l)],2)):(p(),m("div",{key:2,class:a([`${t}-spin-body`,this.themeClass])},[(p(),T(V,{clsPrefix:t,style:u(e.default?"":this.cssVars),stroke:this.stroke,"stroke-width":this.mergedStrokeWidth,radius:this.radius,scale:this.scale,class:a(`${t}-spin`)},null,8,["clsPrefix","style","stroke","stroke-width","radius","scale","class"])),h(()=>l)],2));return this.onRender?.(),e.default?(p(),m("div",{key:3,class:a([`${t}-spin-container`,this.themeClass]),style:u(this.cssVars)},[z("div",{class:a([`${t}-spin-content`,this.active&&`${t}-spin-content--spinning`,this.contentClass]),style:u(this.contentStyle)},[h(()=>e.default?.())],6),B(P,{name:"fade-in-transition"},{default:()=>this.active?c:null},1024)],6)):c}});const J=n("activity",[["path",{d:"M22 12h-2.48a2 2 0 0 0-1.93 1.46l-2.35 8.36a.25.25 0 0 1-.48 0L9.24 2.18a.25.25 0 0 0-.48 0l-2.35 8.36A2 2 0 0 1 4.49 12H2",key:"169zse"}]]);const X=n("ellipsis",[["circle",{cx:"12",cy:"12",r:"1",key:"41hilf"}],["circle",{cx:"19",cy:"12",r:"1",key:"1wjl8i"}],["circle",{cx:"5",cy:"12",r:"1",key:"1pcz8c"}]]);const Y=n("files",[["path",{d:"M15 2h-4a2 2 0 0 0-2 2v11a2 2 0 0 0 2 2h8a2 2 0 0 0 2-2V8",key:"14sh0y"}],["path",{d:"M16.706 2.706A2.4 2.4 0 0 0 15 2v5a1 1 0 0 0 1 1h5a2.4 2.4 0 0 0-.706-1.706z",key:"1970lx"}],["path",{d:"M5 7a2 2 0 0 0-2 2v11a2 2 0 0 0 2 2h8a2 2 0 0 0 1.732-1",key:"l4dndm"}]]);const G=n("folder-open",[["path",{d:"m6 14 1.5-2.9A2 2 0 0 1 9.24 10H20a2 2 0 0 1 1.94 2.5l-1.54 6a2 2 0 0 1-1.95 1.5H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H18a2 2 0 0 1 2 2v2",key:"usdka0"}]]);const Q=n("play",[["path",{d:"M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z",key:"10ikf1"}]]);const Z=n("refresh-cw",[["path",{d:"M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8",key:"v9h5vc"}],["path",{d:"M21 3v5h-5",key:"1q7to0"}],["path",{d:"M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16",key:"3uifl3"}],["path",{d:"M8 16H3v5",key:"1cv678"}]]);const ee=n("upload",[["path",{d:"M12 3v12",key:"1x0j5s"}],["path",{d:"m17 8-5-5-5 5",key:"7q97r8"}],["path",{d:"M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4",key:"ih7n3h"}]]);export{J as A,X as E,Y as F,Q as P,Z as R,U as S,ee as U,G as a};
