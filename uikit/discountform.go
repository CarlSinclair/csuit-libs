package uikit

const DiscountTemplates = `{{ define "discount_switch" }}<div class="form-group">
  <div class="flex flex-between items-center">
    <label for="{{ .ID }}">{{ .Label }}</label>
    <div class="tswitch">
      {{ if .Name }}<input type="hidden" name="{{ .Name }}" value="0">{{ end }}
      <input type="checkbox" class="tswitch-input" id="{{ .ID }}"{{ if .Name }} name="{{ .Name }}" value="1"{{ end }}{{ if .Reveal }} data-reveal="{{ .Reveal }}"{{ end }}{{ if .On }} checked{{ end }}>
      <label for="{{ .ID }}" class="tswitch-label" title="{{ call .T "toggle" }}"><div class="ball"></div></label>
    </div>
  </div>
</div>{{ end }}

{{ define "discount_preset_lists" }}{{ $T := .T }}{{ $L := .L }}
<datalist id="dl-discount-categories">{{ range $L.Categories }}<option value="{{ .Name }}" data-id="{{ .ID }}"></option>{{ end }}</datalist>
<datalist id="dl-discount-items">{{ range $L.Items }}<option value="{{ .Display }}" data-id="{{ .ID }}"></option>{{ end }}</datalist>
<datalist id="dl-discount-subjects">{{ range $L.Categories }}<option value="{{ .Name }}" label="{{ call $T "discount_pair_categories" }}" data-id="category:{{ .ID }}"></option>{{ end }}{{ range $L.Items }}<option value="{{ .Display }}" label="{{ call $T "discount_pair_products" }}" data-id="item:{{ .ID }}"></option>{{ end }}</datalist>
<datalist id="dl-discount-channels">{{ range $L.Channels }}<option value="{{ call $T (printf "discount_channel_%s" .) }}" data-id="{{ . }}"></option>{{ end }}</datalist>
{{ end }}

{{ define "discount_preset_fields" }}{{ $T := .T }}{{ $L := .L }}{{ $p := .P }}{{ $id := .ID }}
<div class="form-group">
  <label for="{{ $id }}-name">{{ call $T "discount_preset_name" }}</label>
  <input type="text" id="{{ $id }}-name" name="label" class="crud-input" maxlength="80" value="{{ $p.Label }}" required>
</div>
<div class="form-group">
  <div class="seg-toggle">
    <label><input type="radio" name="kind" value="amount"{{ if ne $p.Kind "percentage" }} checked{{ end }}><span>{{ call $T "discount_type_fixed" }}</span></label>
    <label><input type="radio" name="kind" value="percentage"{{ if eq $p.Kind "percentage" }} checked{{ end }}><span>{{ call $T "discount_type_percentage" }}</span></label>
  </div>
</div>
<div class="form-group">
  <label for="{{ $id }}-value">{{ call $T "discount_preset_value" }}</label>
  <input type="text" id="{{ $id }}-value" name="value" class="crud-input" inputmode="decimal" value="{{ $p.ValueInput }}" required>
</div>
<div class="form-group">
  <label for="{{ $id }}-code">{{ call $T "discount_code_label" }}</label>
  <input type="text" id="{{ $id }}-code" name="code" class="crud-input" maxlength="64" value="{{ $p.Code }}">
</div>
{{ template "discount_switch" (uiDict "T" $T "ID" (printf "%s-auto_apply" $id) "Name" "auto_apply" "Label" (call $T "discount_auto_apply_label") "On" $p.AutoApply "Reveal" "") }}
<div class="form-group">
  <label>{{ call $T "discount_target_label" }}</label>
  <div class="seg-toggle">
    <label><input type="radio" name="target_type" value="all"{{ if not (or (eq $p.TargetType "category") (eq $p.TargetType "item")) }} checked{{ end }}><span>{{ call $T "discount_target_all" }}</span></label>
    <label><input type="radio" name="target_type" value="category"{{ if eq $p.TargetType "category" }} checked{{ end }}><span>{{ call $T "discount_target_category" }}</span></label>
    <label><input type="radio" name="target_type" value="item"{{ if eq $p.TargetType "item" }} checked{{ end }}><span>{{ call $T "discount_target_product" }}</span></label>
  </div>
</div>
<div class="form-group" data-when-name="target_type" data-when-value="category"{{ if ne $p.TargetType "category" }} hidden{{ end }}>
  <label for="{{ $id }}-cats">{{ call $T "discount_target_categories_label" }}</label>
  <div class="tokenfield" data-tokenfield data-remove-label="{{ call $T "delete_btn" }}">
    <div class="tokenfield-chips">{{ if eq $p.TargetType "category" }}{{ range $L.Categories }}{{ if index $p.TargetSet .ID }}<span class="tokenfield-chip" data-id="{{ .ID }}">{{ .Name }}<button type="button" class="tokenfield-x" data-tokenfield-remove="1" aria-label="{{ call $T "delete_btn" }}">&times;</button><input type="hidden" name="target_categories" value="{{ .ID }}"></span>{{ end }}{{ end }}{{ end }}</div>
    <input type="text" id="{{ $id }}-cats" class="crud-input" list="dl-discount-categories" autocomplete="off" data-tokenfield-input data-name="target_categories" data-invalid-msg="{{ call $T "discount_pick_from_list" }}">
  </div>
</div>
<div class="form-group" data-when-name="target_type" data-when-value="item"{{ if ne $p.TargetType "item" }} hidden{{ end }}>
  <label for="{{ $id }}-prods">{{ call $T "discount_target_products_label" }}</label>
  <div class="tokenfield" data-tokenfield data-remove-label="{{ call $T "delete_btn" }}">
    <div class="tokenfield-chips">{{ if eq $p.TargetType "item" }}{{ range $L.Items }}{{ if index $p.TargetSet .ID }}<span class="tokenfield-chip" data-id="{{ .ID }}">{{ .Display }}<button type="button" class="tokenfield-x" data-tokenfield-remove="1" aria-label="{{ call $T "delete_btn" }}">&times;</button><input type="hidden" name="target_item_ids" value="{{ .ID }}"></span>{{ end }}{{ end }}{{ end }}</div>
    <input type="text" id="{{ $id }}-prods" class="crud-input" list="dl-discount-items" autocomplete="off" data-tokenfield-input data-name="target_item_ids" data-invalid-msg="{{ call $T "discount_pick_from_list" }}">
  </div>
</div>
{{ template "discount_switch" (uiDict "T" $T "ID" (printf "%s-timed" $id) "Name" "" "Label" (call $T "discount_limited_time_label") "On" (or $p.ValidFrom $p.ValidUntil) "Reveal" (printf "%s-timed-box" $id)) }}
<div id="{{ $id }}-timed-box" data-reveal-box{{ if not (or $p.ValidFrom $p.ValidUntil) }} hidden{{ end }}>
  <div class="form-group">
    <label for="{{ $id }}-valid_from">{{ call $T "discount_valid_from_label" }}</label>
    <input type="datetime-local" id="{{ $id }}-valid_from" name="valid_from" class="crud-input" value="{{ $p.ValidFrom }}">
  </div>
  <div class="form-group">
    <label for="{{ $id }}-valid_until">{{ call $T "discount_valid_until_label" }}</label>
    <input type="datetime-local" id="{{ $id }}-valid_until" name="valid_until" class="crud-input" value="{{ $p.ValidUntil }}">
  </div>
</div>
{{ template "discount_switch" (uiDict "T" $T "ID" (printf "%s-rule_staff" $id) "Name" "rule_staff" "Label" (call $T "discount_rule_staff_label") "On" $p.RuleStaff "Reveal" "") }}
{{ template "discount_switch" (uiDict "T" $T "ID" (printf "%s-minitems" $id) "Name" "" "Label" (call $T "discount_rule_min_items_label") "On" $p.RuleMinItems "Reveal" (printf "%s-minitems-box" $id)) }}
<div id="{{ $id }}-minitems-box" class="form-group" data-reveal-box{{ if not $p.RuleMinItems }} hidden{{ end }}>
  <input type="number" id="{{ $id }}-rule_min_items" name="rule_min_items" class="crud-input" min="1" step="1" value="{{ if $p.RuleMinItems }}{{ $p.RuleMinItems }}{{ end }}" aria-label="{{ call $T "discount_rule_min_items_label" }}">
</div>
{{ template "discount_switch" (uiDict "T" $T "ID" (printf "%s-minvalue" $id) "Name" "" "Label" (call $T "discount_rule_min_value_label") "On" $p.RuleMinValue "Reveal" (printf "%s-minvalue-box" $id)) }}
<div id="{{ $id }}-minvalue-box" class="form-group" data-reveal-box{{ if not $p.RuleMinValue }} hidden{{ end }}>
  <input type="text" id="{{ $id }}-rule_min_value" name="rule_min_value" class="crud-input" inputmode="decimal" value="{{ $p.RuleMinValue }}" aria-label="{{ call $T "discount_rule_min_value_label" }}">
</div>
{{ template "discount_switch" (uiDict "T" $T "ID" (printf "%s-channels" $id) "Name" "" "Label" (call $T "discount_rule_channels_label") "On" $p.RuleChannels "Reveal" (printf "%s-channels-box" $id)) }}
<div id="{{ $id }}-channels-box" class="form-group" data-reveal-box{{ if not $p.RuleChannels }} hidden{{ end }}>
  <div class="tokenfield" data-tokenfield data-remove-label="{{ call $T "delete_btn" }}">
    <div class="tokenfield-chips">{{ range $L.Channels }}{{ if index $p.ChannelSet . }}<span class="tokenfield-chip" data-id="{{ . }}">{{ call $T (printf "discount_channel_%s" .) }}<button type="button" class="tokenfield-x" data-tokenfield-remove="1" aria-label="{{ call $T "delete_btn" }}">&times;</button><input type="hidden" name="rule_channels" value="{{ . }}"></span>{{ end }}{{ end }}</div>
    <input type="text" class="crud-input" list="dl-discount-channels" autocomplete="off" data-tokenfield-input data-name="rule_channels" aria-label="{{ call $T "discount_rule_channels_label" }}" data-invalid-msg="{{ call $T "discount_pick_from_list" }}">
  </div>
</div>
{{ $paired := or (index $p.Pairs 0).Subject (index $p.Pairs 1).Subject }}
{{ template "discount_switch" (uiDict "T" $T "ID" (printf "%s-pairing" $id) "Name" "" "Label" (call $T "discount_pair_label") "On" $paired "Reveal" (printf "%s-pairing-box" $id)) }}
<div id="{{ $id }}-pairing-box" class="form-group" data-reveal-box{{ if not $paired }} hidden{{ end }}>
  {{ range $L.PairSlots }}{{ $slot := . }}{{ $pair := index $p.Pairs $slot }}
  <div class="flex gap-10 items-center">
    <input type="text" class="crud-input" list="dl-discount-subjects" autocomplete="off" data-idfield="{{ $id }}-pair-{{ $slot }}" value="{{ range $L.Categories }}{{ if eq $pair.Subject (printf "category:%s" .ID) }}{{ .Name }}{{ end }}{{ end }}{{ range $L.Items }}{{ if eq $pair.Subject (printf "item:%s" .ID) }}{{ .Display }}{{ end }}{{ end }}" aria-label="{{ call $T "discount_pair_label" }}" data-invalid-msg="{{ call $T "discount_pick_from_list" }}">
    <input type="hidden" id="{{ $id }}-pair-{{ $slot }}" name="pair_subject_{{ $slot }}" value="{{ $pair.Subject }}" data-idfield-hidden="1">
    <input type="number" name="pair_qty_{{ $slot }}" class="crud-input" min="1" value="{{ if $pair.Qty }}{{ $pair.Qty }}{{ else }}1{{ end }}" aria-label="{{ call $T "discount_pair_qty_label" }}">
  </div>
  {{ end }}
</div>
{{ range $L.History }}{{ $trig := . }}{{ $h := index $p.Hist $trig }}
{{ template "discount_switch" (uiDict "T" $T "ID" (printf "%s-hist-%s" $id $trig) "Name" (printf "hist_%s" $trig) "Label" (call $T (printf "discount_rule_%s" $trig)) "On" $h.Qty "Reveal" (printf "%s-hist-%s-box" $id $trig)) }}
<div id="{{ $id }}-hist-{{ $trig }}-box" class="form-group" data-reveal-box{{ if not $h.Qty }} hidden{{ end }}>
  <input type="hidden" name="hist_rule_set" value="{{ $trig }}">
  <div class="flex gap-10 items-center">
    <input type="text" class="crud-input" list="dl-discount-subjects" autocomplete="off" data-idfield="{{ $id }}-hist-{{ $trig }}-subject" placeholder="{{ call $T "discount_rule_any_service" }}" value="{{ range $L.Categories }}{{ if eq $h.Subject (printf "category:%s" .ID) }}{{ .Name }}{{ end }}{{ end }}{{ range $L.Items }}{{ if eq $h.Subject (printf "item:%s" .ID) }}{{ .Display }}{{ end }}{{ end }}" aria-label="{{ call $T (printf "discount_rule_%s" $trig) }}" data-invalid-msg="{{ call $T "discount_pick_from_list" }}">
    <input type="hidden" id="{{ $id }}-hist-{{ $trig }}-subject" name="hist_subject_{{ $trig }}" value="{{ $h.Subject }}" data-idfield-hidden="1">
    <input type="number" name="hist_qty_{{ $trig }}" class="crud-input" min="1" value="{{ if $h.Qty }}{{ $h.Qty }}{{ else }}1{{ end }}" aria-label="{{ call $T "discount_rule_min_count" }}">
  </div>
</div>
{{ end }}
{{ if .FullPay }}{{ template "discount_switch" (uiDict "T" $T "ID" (printf "%s-full_payment" $id) "Name" "require_full_payment" "Label" (call $T "discount_require_full_payment") "On" $p.RequireFullPayment "Reveal" "") }}{{ end }}
<div class="form-group">
  <label for="{{ $id }}-max_uses">{{ call $T "discount_max_uses_label" }}</label>
  <input type="number" id="{{ $id }}-max_uses" name="max_uses" class="crud-input" min="0" step="1" value="{{ if $p.MaxUses }}{{ $p.MaxUses }}{{ end }}">
</div>
{{ end }}

{{ define "discount_presets_card" }}{{ $T := .T }}{{ $C := .C }}{{ $M := .M }}{{ $CSRF := .CSRF }}{{ $FA := .FA }}
<div class="card bg-muted mt-20" id="discount-presets">
  <div class="flex flex-between items-center">
    <h3 class="mt-0">{{ call $T "discount_presets_title" }}{{ uiHint (call $T "discount_presets_title") (call $T "discount_presets_hint") }}</h3>
    {{ if not $C.Lock }}<a href="#modal-discount-preset-add" class="btn-icon-only" title="{{ call $T "discount_presets_add" }}" aria-label="{{ call $T "discount_presets_add" }}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-plus"></use></svg></a>{{ end }}
  </div>
  {{ if $C.Lock }}{{ $C.Lock }}{{ else }}
  <form action="{{ $C.Action }}" method="POST" class="mt-15" {{ .SA }}>
    {{ with .FlashOK }}<input type="hidden" name="_flash_ok" value="{{ . }}">{{ end }}
    <input type="hidden" name="csrf_token" value="{{ $CSRF }}">
    <input type="hidden" name="action" value="stacking">
    <div class="flex flex-between items-center">
      <label for="discount_stacking"><strong>{{ call $T "discount_stacking_label" }}</strong>{{ uiHint (call $T "discount_stacking_title") (call $T "discount_stacking_hint") }}</label>
      <div class="tswitch">
        <input type="hidden" name="discount_stacking" value="0">
        <input type="checkbox" class="tswitch-input" id="discount_stacking" name="discount_stacking" value="1" {{ if $C.Stacking }}checked{{ end }}>
        <label for="discount_stacking" class="tswitch-label" title="{{ call $T "toggle" }}"><div class="ball"></div></label>
      </div>
    </div>
    <button type="submit" class="btn btn-primary btn-icon-only hidden" data-autosave-save="1" aria-label="{{ call $T "save_btn" }}" title="{{ call $T "save_btn" }}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button>
  </form>
  {{ if $C.LoadError }}<div class="alert alert-error">{{ call $T "discount_preset_load_failed" }}</div>{{ end }}
  {{ if $C.Rows }}
  <div class="table-container">
    <table>
      <thead>
        <tr>
          <th>{{ call $T "discount_preset_name" }}</th>
          <th>{{ call $T "discount_preset_value" }}</th>
          <th>{{ call $T "status" }}</th>
          <th></th>
        </tr>
      </thead>
      <tbody>
        {{ range $C.Rows }}
        <tr>
          <td>{{ .Label }}</td>
          <td>{{ if eq .Kind "percentage" }}{{ .Value }}%{{ else }}{{ call $M .Value }}{{ end }}</td>
          <td>{{ if .Active }}{{ call $T "active_status" }}{{ else }}{{ call $T "inactive" }}{{ end }}</td>
          <td>
            <a href="#modal-discount-preset-edit-{{ .ID }}" class="btn-icon-only" title="{{ call $T "edit_btn" }}" aria-label="{{ call $T "edit_btn" }}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-edit"></use></svg></a>
          </td>
        </tr>
        {{ end }}
      </tbody>
    </table>
  </div>
  {{ else }}
  <p class="opacity-70 mt-15">{{ call $T "no_results" }}</p>
  {{ end }}
  {{ end }}
</div>
{{ end }}

{{ define "discount_preset_modals" }}{{ if not .C.Lock }}{{ $T := .T }}{{ $C := .C }}{{ $M := .M }}{{ $CSRF := .CSRF }}{{ $FA := .FA }}
{{ template "discount_preset_lists" (uiDict "T" $T "L" $C.Lists) }}
<div id="modal-discount-preset-add" class="modal">
  <a href="#discount-presets" class="modal-close-overlay"></a>
  <div class="modal-content modal-auth">
    <a href="#discount-presets" class="close-x">&times;</a>
    <h2>{{ call $T "discount_presets_add" }}</h2>
    <form action="{{ $C.Action }}" method="POST" {{ $FA }}>
      <input type="hidden" name="csrf_token" value="{{ $CSRF }}">
      <input type="hidden" name="action" value="add">
      <input type="hidden" name="active" value="1">
      {{ template "discount_preset_fields" (uiDict "T" $T "L" $C.Lists "P" $C.Blank "ID" "dp-add" "FullPay" $C.FullPay) }}
      <div class="form-actions">
        <button type="submit" class="btn-icon-only" aria-label="{{ call $T "save_btn" }}" title="{{ call $T "save_btn" }}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button>
      </div>
    </form>
  </div>
</div>
{{ range $C.Rows }}{{ $row := . }}
<div id="modal-discount-preset-edit-{{ .ID }}" class="modal">
  <a href="#discount-presets" class="modal-close-overlay"></a>
  <div class="modal-content modal-auth">
    <a href="#discount-presets" class="close-x">&times;</a>
    <h2>{{ call $T "edit_btn" }}</h2>
    <form id="discount-preset-del-{{ .ID }}" action="{{ $C.Action }}" method="POST" data-confirm-submit="{{ call $T "discount_preset_delete_confirm" }}" {{ $FA }}>
      <input type="hidden" name="csrf_token" value="{{ $CSRF }}">
      <input type="hidden" name="action" value="delete">
      <input type="hidden" name="id" value="{{ .ID }}">
    </form>
    <form action="{{ $C.Action }}" method="POST" {{ $FA }}>
      <input type="hidden" name="csrf_token" value="{{ $CSRF }}">
      <input type="hidden" name="action" value="save">
      <input type="hidden" name="id" value="{{ .ID }}">
      {{ template "discount_preset_fields" (uiDict "T" $T "L" $C.Lists "P" $row.PresetForm "ID" (printf "dp-%d" .ID) "FullPay" $C.FullPay) }}
      {{ template "discount_switch" (uiDict "T" $T "ID" (printf "dp-%d-active" .ID) "Name" "active" "Label" (call $T "active_status") "On" .Active "Reveal" "") }}
      <div class="form-actions flex gap-10">
        <button type="submit" class="btn-icon-only" aria-label="{{ call $T "save_btn" }}" title="{{ call $T "save_btn" }}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button>
        <button type="submit" form="discount-preset-del-{{ .ID }}" class="btn btn-danger btn-icon" title="{{ call $T "delete_btn" }}" aria-label="{{ call $T "delete_btn" }}"><svg class="icon icon-white"><use href="/static/ui/ui-icons.svg#fa-trash"></use></svg></button>
      </div>
    </form>
  </div>
</div>
{{ end }}
{{ end }}{{ end }}`
