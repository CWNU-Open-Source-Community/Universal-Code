package browserruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"math"
	"net/url"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
)

// WorkspacePreviewPathPrefix marks the desktop's single-use loopback URLs.
// It is a replay guard, never proof of permission to inspect a frame.
const WorkspacePreviewPathPrefix = "/uc-workspace-preview-"

// IsWorkspacePreviewURL recognizes the host's reserved path even when the
// caller adds a query or fragment. rand.Text produces at least 26 base32 digits.
func IsWorkspacePreviewURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil {
		return false
	}
	token, ok := strings.CutPrefix(u.Path, WorkspacePreviewPathPrefix)
	if !ok || len(token) < 26 {
		return false
	}
	for _, ch := range token {
		if (ch < 'A' || ch > 'Z') && (ch < '2' || ch > '7') {
			return false
		}
	}
	return true
}

// A preview is pinned to one exact navigation in this runtime. Neither an
// arbitrary loopback URL nor a page with a similar iframe enables this path.
type agentBrowserPreviewFrame struct {
	ID, ParentID, LoaderID, URL string
}

type agentBrowserPreview struct {
	root, child agentBrowserPreviewFrame
	fixed       AgentBrowserViewport
}

// NavigateWorkspacePreview is only for a host-resolved workspace_path. It
// accepts the desktop's one-use local URL, never a frame ID or user script.
func (r *AgentBrowserRuntime) NavigateWorkspacePreview(ctx context.Context, target string, viewport *AgentBrowserViewport) (AgentBrowserNavigation, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" ||
		len(u.Path) <= 1 || strings.Contains(u.Path[1:], "/") || u.RawQuery != "" || u.Fragment != "" || r.scope != nil {
		return AgentBrowserNavigation{}, ErrBrowserRuntimeBoundary
	}
	return r.navigate(ctx, target, viewport, true)
}

// The trusted shell contains only the sandboxed document. A sized preview
// changes the child's CSS layout, then scales that frame to fit the pane.
const agentBrowserPreviewShellFunction = `function(){
 const frames=document.querySelectorAll('iframe'), f=frames[0];
 if(document.documentElement.dataset.preview!=='ready' || frames.length!==1 ||
    f.parentElement!==document.body || !f.hasAttribute('srcdoc') ||
    f.getAttribute('sandbox')!=='allow-scripts' || f.referrerPolicy!=='no-referrer' ||
    f.clientLeft!==0 || f.clientTop!==0 || f.offsetWidth!==f.clientWidth || f.offsetHeight!==f.clientHeight ||
    document.elementFromPoint(innerWidth/2,innerHeight/2)!==f) return null;
 const transform=getComputedStyle(f).transform;
 if(transform!=='none'){
   const m=new DOMMatrixReadOnly(transform);
   if(!m.is2D || m.a<=0 || m.a!==m.d || m.b!==0 || m.c!==0) return null;
 }
 const b=f.getBoundingClientRect();
 return {outer:{width:innerWidth,height:innerHeight},viewport:{width:f.clientWidth,height:f.clientHeight},
         rect:{x:b.x,y:b.y,width:b.width,height:b.height}};
}`

type agentBrowserPreviewGeometry struct {
	Outer, Viewport AgentBrowserViewport
	Rect            AgentBrowserRect
}

func (r *AgentBrowserRuntime) readPreviewGeometry(ctx context.Context, world int64, fixed AgentBrowserViewport) (agentBrowserPreviewGeometry, error) {
	var g agentBrowserPreviewGeometry
	if err := r.observeInWorld(ctx, world, agentBrowserPreviewShellFunction, &g); err != nil {
		return g, err
	}
	if fixed.Width == 0 {
		fixed = g.Outer
	}
	ow, oh := float64(g.Outer.Width), float64(g.Outer.Height)
	if ow < 1 || oh < 1 || g.Viewport != fixed {
		return g, ErrAgentBrowserTargetChanged
	}
	w, h := float64(fixed.Width), float64(fixed.Height)
	scale := min(1, ow/w, oh/h)
	// WebView2 can round fractional layout edges at non-integral DPI.
	if math.Abs(g.Rect.X-(ow-w*scale)/2) > .5 || math.Abs(g.Rect.Y-(oh-h*scale)/2) > .5 ||
		math.Abs(g.Rect.Width-w*scale) > .5 || math.Abs(g.Rect.Height-h*scale) > .5 || g.Rect.Width < 1 || g.Rect.Height < 1 {
		return g, ErrAgentBrowserTargetChanged
	}
	return g, nil
}

// Never cache the presentation transform: a pane resize changes the mapping
// without changing the fixed layout viewport in the child document.
func (r *AgentBrowserRuntime) previewGeometryAtEpoch(ctx context.Context, epoch uint64) (agentBrowserPreviewGeometry, error) {
	r.mu.Lock()
	preview, current := r.preview, r.epoch
	r.mu.Unlock()
	if current != epoch {
		return agentBrowserPreviewGeometry{}, ErrAgentBrowserStaleReference
	}
	if preview == nil || preview.fixed.Width == 0 {
		return agentBrowserPreviewGeometry{}, nil
	}
	world, err := r.worldForFrame(ctx, preview.root.ID)
	if err != nil {
		return agentBrowserPreviewGeometry{}, err
	}
	g, err := r.readPreviewGeometry(ctx, world, preview.fixed)
	if err != nil {
		return agentBrowserPreviewGeometry{}, err
	}
	if err := r.checkPreviewFrame(ctx, *preview); err != nil {
		return agentBrowserPreviewGeometry{}, err
	}
	return g, r.check(ctx, epoch)
}

func (g agentBrowserPreviewGeometry) mapMouse(params map[string]any) error {
	x, okX := params["x"].(float64)
	y, okY := params["y"].(float64)
	w, h := float64(g.Viewport.Width), float64(g.Viewport.Height)
	if !okX || !okY || !(x >= 0 && x < w && y >= 0 && y < h) {
		return ErrAgentBrowserTargetChanged
	}
	params["x"] = g.Rect.X + x*g.Rect.Width/w
	params["y"] = g.Rect.Y + y*g.Rect.Height/h
	return nil
}

// Remove only the shell margins from captured device pixels. A high-DPI or
// scaled preview's PNG dimensions need not match its CSS viewport.
func (g agentBrowserPreviewGeometry) crop(data []byte, config image.Config) ([]byte, error) {
	xScale := float64(config.Width) / float64(g.Outer.Width)
	yScale := float64(config.Height) / float64(g.Outer.Height)
	b := g.Rect
	crop := image.Rect(int(math.Round(b.X*xScale)), int(math.Round(b.Y*yScale)),
		int(math.Round((b.X+b.Width)*xScale)), int(math.Round((b.Y+b.Height)*yScale)))
	full := image.Rect(0, 0, config.Width, config.Height)
	if crop.Empty() || !crop.In(full) {
		return nil, ErrAgentBrowserScreenshotUnavailable
	}
	if crop == full {
		return data, nil
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	source, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil, ErrAgentBrowserScreenshotUnavailable
	}
	var result bytes.Buffer
	if err := png.Encode(&result, source.SubImage(crop)); err != nil {
		return nil, err
	}
	return result.Bytes(), nil
}

func (r *AgentBrowserRuntime) previewFrameTree(ctx context.Context) (agentBrowserPreview, error) {
	var tree struct {
		FrameTree struct {
			Frame       agentBrowserPreviewFrame
			ChildFrames []struct{ Frame agentBrowserPreviewFrame }
		}
	}
	if err := r.call(ctx, "Page.getFrameTree", map[string]any{}, &tree); err != nil {
		return agentBrowserPreview{}, err
	}
	if len(tree.FrameTree.ChildFrames) != 1 {
		return agentBrowserPreview{}, ErrAgentBrowserTargetChanged
	}
	return agentBrowserPreview{root: tree.FrameTree.Frame, child: tree.FrameTree.ChildFrames[0].Frame}, nil
}

func (r *AgentBrowserRuntime) bindPreviewFrame(ctx context.Context, doc agentBrowserDocument, world int64, frame, loader, target string, fixed AgentBrowserViewport) (AgentBrowserViewport, error) {
	if frame == "" || loader == "" || doc.url != target {
		return AgentBrowserViewport{}, ErrAgentBrowserTargetChanged
	}
	g, err := r.readPreviewGeometry(ctx, world, fixed)
	if err != nil {
		return AgentBrowserViewport{}, err
	}
	binding, err := r.previewFrameTree(ctx)
	if err != nil {
		return AgentBrowserViewport{}, err
	}
	if binding.root != (agentBrowserPreviewFrame{ID: frame, LoaderID: loader, URL: target}) ||
		binding.child.ParentID != frame || binding.child.ID == "" || binding.child.ID == frame ||
		binding.child.LoaderID == "" || binding.child.URL != "about:srcdoc" {
		return AgentBrowserViewport{}, ErrAgentBrowserTargetChanged
	}
	child, err := r.worldForFrame(ctx, binding.child.ID)
	if err != nil {
		return AgentBrowserViewport{}, err
	}
	actual, err := r.viewportInWorld(ctx, child)
	if err != nil {
		return AgentBrowserViewport{}, err
	}
	if current, err := r.previewFrameTree(ctx); err != nil || current != binding || actual != g.Viewport {
		return AgentBrowserViewport{}, ErrAgentBrowserTargetChanged
	}
	if err := r.check(ctx, doc.epoch); err != nil {
		return AgentBrowserViewport{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.epoch != doc.epoch || r.frame != frame || r.loader != loader || r.currentURL != target {
		return AgentBrowserViewport{}, ErrAgentBrowserStaleReference
	}
	binding.fixed = fixed
	r.preview = &binding
	return actual, nil
}

func (r *AgentBrowserRuntime) invalidatePreviewFrameLocked(frame string) {
	if r.preview != nil && (r.preview.child.ID == frame || r.preview.root.ID == frame) {
		r.preview = nil
		r.invalidateNetworkLocked()
		r.invalidateLocked()
	}
}

func (r *AgentBrowserRuntime) checkPreviewFrame(ctx context.Context, expected agentBrowserPreview) error {
	current, err := r.previewFrameTree(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.preview == nil || *r.preview != expected {
		return ErrAgentBrowserStaleReference
	}
	if err != nil || current.root != expected.root || current.child != expected.child {
		r.invalidatePreviewFrameLocked(expected.child.ID)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrAgentBrowserStaleReference
	}
	return nil
}

// A child can be replaced without a top-level navigation. Recheck the exact
// binding and cancel the native queue entry if it changes before dispatch.
func (r *AgentBrowserRuntime) inputForReference(ctx context.Context, ref agentBrowserRef, method string, params map[string]any) error {
	if ref.preview == nil {
		return r.input(ctx, method, params)
	}
	err := r.checkPreviewFrame(ctx, *ref.preview)
	if err == nil {
		err = r.check(ctx, ref.epoch)
	}
	if err == nil {
		err = r.inputMethodAtEpoch(ctx, ref.epoch, method, params)
		if !errors.Is(err, ErrAgentBrowserStaleReference) {
			return err
		}
	}
	if params["type"] == "mouseReleased" || params["type"] == "keyUp" {
		return r.unknown(err)
	}
	return err
}

// The default document target accepts page shortcuts. A focused descendant,
// including a shadow-tree editor, must not be mistaken for that target.
const agentBrowserPreviewSpaceTarget = `function(){
 const el=document.activeElement;
 if(!document.hasFocus()||document.designMode!=='off'||!el||el.isContentEditable)return false;
 if(el instanceof HTMLButtonElement)return el.matches(':focus:enabled')&&el.getAttribute('aria-disabled')!=='true';
 return el instanceof HTMLBodyElement&&el===document.body&&!el.matches(':focus-within');
}`

func (r *AgentBrowserRuntime) previewSpace(ctx context.Context) (AgentBrowserInteraction, error) {
	r.mu.Lock()
	ref := agentBrowserRef{epoch: r.epoch, preview: r.preview}
	r.mu.Unlock()
	if ref.preview == nil {
		return AgentBrowserInteraction{}, ErrBrowserRuntimeBoundary
	}
	if err := r.checkPreviewFrame(ctx, *ref.preview); err != nil {
		return AgentBrowserInteraction{}, err
	}
	world, err := r.worldForFrame(ctx, ref.preview.child.ID)
	if err != nil {
		return AgentBrowserInteraction{}, err
	}
	// Send a physical key sequence only, never a char event or text payload.
	for _, kind := range []string{"rawKeyDown", "keyUp"} {
		var allowed bool
		err = r.observeInWorld(ctx, world, agentBrowserPreviewSpaceTarget, &allowed)
		if err == nil && !allowed {
			err = ErrAgentBrowserTargetChanged
		}
		if err != nil {
			if kind == "keyUp" {
				return AgentBrowserInteraction{}, r.unknown(err)
			}
			return AgentBrowserInteraction{}, err
		}
		params := map[string]any{"type": kind, "key": " ", "code": "Space", "windowsVirtualKeyCode": 32}
		if err := r.inputForReference(ctx, ref, "Input.dispatchKeyEvent", params); err != nil {
			return AgentBrowserInteraction{}, err
		}
	}
	return r.interaction("key"), nil
}

const agentBrowserSVGGroupsCoverage = " Separate svg_groups.boxes include up to 16 named groups. rect=[x,y,width,height] in viewport CSS px. Boxes cannot prove pixel visibility, occlusion or contact."

// Scan independently from layout.nodes. Descend only through drawing
// containers in SVG, never into definitions, masks or foreign content.
const agentBrowserPreviewSVGGroups = `function(clippedRect,afterSubtree){
 const walk=document.createTreeWalker(document,1), boxes=[];
 const containers=new Set(['svg','g','a','switch']);
 const next=el=>el instanceof SVGElement&&!containers.has(el.localName)?afterSubtree(walk):walk.nextNode();
 let scanned=0,candidates=0,sawSVG=false,truncated=false;
 for(let el=walk.nextNode();el;el=next(el)){
   if(++scanned>1024){truncated=truncated||sawSVG;break;}
   if(!(el instanceof SVGElement))continue;
   sawSVG=true;
   if(!(el instanceof SVGGElement)||!el.ownerSVGElement||!el.id)continue;
   if(++candidates>64){truncated=true;break;}
   const id=el.id;
   if(id.length>160){truncated=true;continue;}
   if(!id.trim())continue;
   const r=clippedRect(el)?.rect;
   if(!r)continue;
   const rect=[r.x,r.y,r.width,r.height].map(v=>Math.round(v*100)/100);
   if(!rect.every(Number.isFinite)||rect[2]<=0||rect[3]<=0)continue;
   if(boxes.length===16){truncated=true;break;}
   boxes.push({id,rect});
 }
 if(boxes.length||truncated)return {boxes,truncated};
}`

// Probe a fixed set of SVG attributes only in the pinned preview. The length
// parser is detached from the document. Never return values or error strings.
const agentBrowserPreviewSVGParse = `function(){
 const ns='http://www.w3.org/2000/svg', walk=document.createTreeWalker(document,1);
 const box=['x','y','width','height','transform'], points=['x1','y1','x2','y2'], transform=['transform'];
 const attributes={
   svg:box,image:box,use:box,foreignObject:box,rect:[...box,'rx','ry'],
   circle:['cx','cy','r','transform'],ellipse:['cx','cy','rx','ry','transform'],
   line:[...points,'transform'],linearGradient:[...points,'gradientTransform'],
   radialGradient:['cx','cy','r','fx','fy','fr','gradientTransform'],
   pattern:['x','y','width','height','patternTransform'],
   path:['d','transform'],g:transform,text:transform,polygon:transform,polyline:transform,clipPath:transform
 };
 const ordinals=Object.create(null),unparsed=[];
 let length,parsed=0,scanned=0,truncated=false,el;
 // Only use engines that parse the path data inside the CSS string. The
 // alphabet excludes quotes, escapes, CSS functions and script fragments.
 const parsesPath=typeof CSS!=='undefined'&&typeof CSS.supports==='function'&&
   CSS.supports('d','path("M0 0L1 1")')&&!CSS.supports('d','path("M0 0L1")');
 let pathsLeft=256,pathCharsLeft=32768;
 scan:while(scanned<1024 && (el=walk.nextNode())){
   scanned++;
   const tag=el.localName;
   if(el.namespaceURI!==ns||!Object.hasOwn(attributes,tag))continue;
   const ordinal=ordinals[tag]=(ordinals[tag]||0)+1;
   for(const attribute of attributes[tag]){
     const raw=el.getAttribute(attribute);
     if(!raw)continue;
     if(attribute==='d'){
       if(!parsesPath||el.firstElementChild||el.style.d)continue;
       if(!pathsLeft||raw.length>pathCharsLeft){truncated=true;continue;}
       pathsLeft--;
       pathCharsLeft-=raw.length;
       if(!/^[MmZzLlHhVvCcSsQqTtAaEe0-9.,+ \t\r\n-]+$/.test(raw))continue;
       const data=raw.replace(/[ \t\r\n]+/g,' ').trim();
       if(!data)continue;
       if(CSS.supports('d','path("'+data+'")')){parsed++;continue;}
     }else{
       if(raw.length>256){truncated=true;continue;}
       const value=raw.trim();
       if(!value)continue;
       if(attribute==='transform'||attribute==='gradientTransform'||attribute==='patternTransform'){
         const items=el[attribute]?.baseVal?.numberOfItems;
         if(value==='none'||items===undefined)continue;
         if(items>0){parsed++;continue;}
       }else{
         if(/^(calc|var|min|max|clamp|env|attr)\s*\(/i.test(value))continue;
         length??=document.createElementNS(ns,'svg').createSVGLength();
         try{length.valueAsString=value;parsed++;continue;}catch(err){
           if(err.name!=='SyntaxError'||CSS.supports('margin-left',value)||CSS.supports('width',value))continue;
         }
       }
     }
     if(unparsed.length===8){truncated=true;break scan;}
     unparsed.push({tag,ordinal,attribute});
   }
 }
 if(parsed||unparsed.length||truncated)return {parsed,unparsed,truncated:truncated||scanned===1024};
}`

// Only hint when a computed animation has a positive duration and no document
// stylesheet defines any keyframes. Never return names, rules or page code.
const agentBrowserPreviewMissingKeyframes = `function(){
 if(matchMedia('(prefers-reduced-motion: reduce)').matches)return false;
 const walk=document.createTreeWalker(document,1);
 let named=false,remaining=512;
 for(let i=0;i<512;i++){
   const el=walk.nextNode();
   if(!el)break;
   const c=getComputedStyle(el),name=c.animationName;
   if(!name||name==='none'||name.length>256||name.includes(',')||c.animationPlayState!=='running'||
      c.animationIterationCount==='0'||!(parseFloat(c.animationDuration)>0)||c.display==='none'||c.visibility!=='visible')continue;
   named=true;break;
 }
 if(!named)return false;
 function noKeyframes(rules,depth){
   if(depth>8||rules.length>remaining)return false;
   remaining-=rules.length;
   for(const rule of rules){
     if(rule instanceof CSSKeyframesRule||rule instanceof CSSImportRule)return false;
     if(rule.cssRules?.length&&!noKeyframes(rule.cssRules,depth+1))return false;
   }
   return true;
 }
 try{
   for(const sheets of [document.styleSheets,document.adoptedStyleSheets]){
     if(!sheets||sheets.length>16)return false;
     for(const sheet of sheets)if(!noKeyframes(sheet.cssRules,0))return false;
   }
 }catch(err){if(err.name==='SecurityError')return false;throw err;}
 return true;
}`

// Only the sandboxed preview reports bounded Web Animations state. This does
// not observe timers, canvas frames, video playback or SVG SMIL timelines.
const agentBrowserPreviewDocumentFunction = `function(){
 const page=(` + agentBrowserDocumentFunction + `).call(document,` + agentBrowserPreviewSVGGroups + `);
 const svg=(` + agentBrowserPreviewSVGParse + `)();
 if(svg)page.layout.svg_parse=svg;
 // Read existing HTML image state only. Never start a fetch or force decoding.
 const images=document.images, imageState={scanned:0,broken:0,pending:0,limited:!!images[64]};
 for(let i=0;i<64&&images[i];i++){
   const img=images[i];
   if(!img.currentSrc&&!img.getAttribute('src')?.trim()&&!img.getAttribute('srcset')?.trim())continue;
   imageState.scanned++;
   if(!img.complete)imageState.pending++;
   else if(img.naturalWidth===0)imageState.broken++;
 }
 if(imageState.scanned||imageState.limited)page.layout.images=imageState;
 const animations=document.getAnimations();
 const counts={running:0,paused:0,finished:0,pending:0,zero_rate:0,svg_transform_overlaps:0,truncated:animations.length>256};
 let framesLeft=1024;
 for(let i=0;i<Math.min(256,animations.length);i++){
   const a=animations[i], state=a.playState;
   if(state==='running'||state==='paused'||state==='finished') counts[state]++;
   if(a.pending) counts.pending++;
   if(a.playbackRate===0) counts.zero_rate++;
   // Only request keyframes for SVG elements with their own transform.
   // A keyframe can override the effect's composite. Count an animation once.
   try{
     const effect=a.effect, target=effect?.target;
     if(!(target instanceof SVGElement)||effect.pseudoElement||
        !target.hasAttribute('transform')||!target.transform?.baseVal?.numberOfItems)continue;
     if(!framesLeft){counts.truncated=true;continue;}
     const frames=effect.getKeyframes(), limit=Math.min(framesLeft,frames.length);
     framesLeft-=limit;
     if(limit<frames.length)counts.truncated=true;
     for(let j=0;j<limit;j++){
       const frame=frames[j];
       if(!Object.hasOwn(frame,'transform'))continue;
       const composite=frame.composite==='auto'||frame.composite==null?effect.composite:frame.composite;
       if(composite==='replace'){counts.svg_transform_overlaps++;break;}
       if(composite!=='add'&&composite!=='accumulate')counts.truncated=true;
     }
   }catch{counts.truncated=true;}
 }
 if(!animations.length&&(` + agentBrowserPreviewMissingKeyframes + `)())counts.css_named_without_keyframes=true;
 page.layout.animations=counts;
 return page;
}`

func (r *AgentBrowserRuntime) observePreviewDocument(ctx context.Context, world int64, page *agentBrowserPage) error {
	if err := r.observeInWorld(ctx, world, agentBrowserPreviewDocumentFunction, page); err != nil {
		return err
	}
	if page.Layout != nil {
		page.Layout.Coverage = strings.Replace(page.Layout.Coverage, "Main-frame", "Isolated workspace preview: SVG outer boxes only (no descendants),", 1)
		if groups := page.Layout.SVGGroups; groups != nil {
			for i := range groups.Boxes {
				groups.Boxes[i].ID = redact.String(groups.Boxes[i].ID)
			}
			page.Layout.Coverage += agentBrowserSVGGroupsCoverage
		}
	}
	return nil
}

func (r *AgentBrowserRuntime) observeInWorld(ctx context.Context, world int64, function string, out any) error {
	var response struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails json.RawMessage
	}
	if err := r.call(ctx, "Runtime.callFunctionOn", map[string]any{
		"executionContextId": world, "returnByValue": true, "silent": true,
		"functionDeclaration": function,
	}, &response); err != nil {
		return err
	}
	if len(response.ExceptionDetails) != 0 || len(response.Result.Value) == 0 {
		return ErrAgentBrowserTargetChanged
	}
	return json.Unmarshal(response.Result.Value, out)
}
