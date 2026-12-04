-- Hearth's player overlay for mpv, styled after Chromecast with Google TV:
-- a soft gradient at the bottom, the title, a thin progress bar with elapsed and total
-- time, and skips that add up while you keep pressing (+10, +20, +30 s…) before jumping.
-- Down (or the menu button) opens Subtitles / Audio / Speed.
local mp = require 'mp'
local assdraw = require 'mp.assdraw'
local utils = require 'mp.utils'

-- Skip intro / up next: hearthd passes a JSON file with the intro/recap stretches, where
-- the credits start and the next episode (script-opts hearth-extras=<path>).
local opts = { extras = '' }
require('mp.options').read_options(opts, 'hearth')
local extras = { skips = {}, credits = 0 }
if opts.extras ~= '' then
  local f = io.open(opts.extras, 'r')
  if f then
    extras = utils.parse_json(f:read('*a')) or extras
    f:close()
  end
end
extras.skips = extras.skips or {}
local UPNEXT_SECONDS = 10

local W, H = 1920, 1080
local X1, X2 = 120, 1800       -- progress bar ends
local BAR_Y = 960              -- progress bar centre line
local HIDE_AFTER = 4           -- seconds the overlay stays up while playing
local COMMIT_AFTER = 0.75      -- seconds after the last skip press before jumping

local TEXT = 'F5F3F2'          -- #F2F3F5 in ASS (BGR) order
local DIM = 'B9B3AE'           -- #AEB3B9
local ACCENT = 'FFA27A'        -- #7AA2FF

local ov = mp.create_osd_overlay('ass-events')
ov.res_x, ov.res_y = W, H

local visible = false
local hide_timer, commit_timer
local pending = nil            -- { base = seconds, delta = seconds }
local menu = nil               -- { title, items = { {label, on, run} }, sel, parent }
local upnext = nil             -- { left = seconds } while the up-next countdown runs
local upnext_dismissed = false -- Back pressed on the card: let the credits play
local pause_info = false       -- the pause screen (details and cast) is up
local pause_timer = nil
local faces_up = {}            -- overlay ids showing cast photos
local together_n = 0           -- how many are watching together (from hearthd)

-- ---------- helpers ----------

local function fmt(t)
  if not t or t < 0 then t = 0 end
  t = math.floor(t + 0.5)
  local h, m, s = math.floor(t / 3600), math.floor(t % 3600 / 60), t % 60
  if h > 0 then return string.format('%d:%02d:%02d', h, m, s) end
  return string.format('%d:%02d', m, s)
end

local function esc(s)
  s = tostring(s or '')
  return (s:gsub('\\', '\\\\'):gsub('{', '\\{'):gsub('}', '\\}'):gsub('\n', ' '))
end

-- A rounded rectangle as ASS drawing commands.
local function rrect(a, x1, y1, x2, y2, r)
  r = math.min(r, (x2 - x1) / 2, (y2 - y1) / 2)
  local k = r * 0.4477
  a:move_to(x1 + r, y1)
  a:line_to(x2 - r, y1)
  a:bezier_curve(x2 - k, y1, x2, y1 + k, x2, y1 + r)
  a:line_to(x2, y2 - r)
  a:bezier_curve(x2, y2 - k, x2 - k, y2, x2 - r, y2)
  a:line_to(x1 + r, y2)
  a:bezier_curve(x1 + k, y2, x1, y2 - k, x1, y2 - r)
  a:line_to(x1, y1 + r)
  a:bezier_curve(x1, y1 + k, x1 + k, y1, x1 + r, y1)
end

-- One filled shape: colour (BGR hex), alpha (00 opaque .. FF clear), extra tags, drawing fn.
local function shape(out, color, alpha, tags, draw)
  local a = assdraw.ass_new()
  a:new_event()
  a:append(string.format('{\\an7\\pos(0,0)\\bord0\\shad0\\1c&H%s&\\1a&H%s&%s}', color, alpha, tags or ''))
  a:draw_start()
  draw(a)
  a:draw_stop()
  out[#out + 1] = a.text
end

local function text(out, an, x, y, size, color, body, extra)
  out[#out + 1] = string.format(
    '{\\an%d\\pos(%d,%d)\\fnInter\\fs%d\\bord0\\shad0\\1c&H%s&%s}%s',
    an, x, y, size, color, extra or '', body)
end

-- ---------- state ----------

local function duration() return mp.get_property_number('duration') end
local function position()
  if pending then return pending.base + pending.delta end
  return mp.get_property_number('time-pos') or 0
end
local function paused() return mp.get_property_bool('pause') end

-- The intro/recap being played right now, if any (gone 1.5 s before its end).
local function current_skip()
  local pos = mp.get_property_number('time-pos') or 0
  for _, k in ipairs(extras.skips) do
    if pos >= k.start and pos < k['end'] - 1.5 then return k end
  end
  return nil
end

-- Where the up-next card appears: the credits, else 25 s before the end.
local function upnext_at()
  if not extras.next then return nil end
  local dur = duration()
  if extras.credits and extras.credits > 0 then return extras.credits end
  if dur and dur > 120 then return dur - 25 end
  return nil
end

-- ---------- drawing ----------

local function draw_menu(out)
  -- A panel on the right, like Google TV's playback settings.
  local x1, x2 = W - 640, W - 80
  local row_h = 72
  local n = #menu.items
  local top = math.max(80, (H - (n * row_h + 120)) / 2)
  shape(out, '000000', '50', '\\blur120', function(a) a:rect_cw(W - 900, 0, W, H) end)
  shape(out, '1E1A17', '10', '', function(a) rrect(a, x1, top, x2, top + 100 + n * row_h, 24) end)
  text(out, 7, x1 + 40, top + 30, 34, TEXT, esc(menu.title), '\\b1')
  for i, it in ipairs(menu.items) do
    local y = top + 96 + (i - 1) * row_h
    if i == menu.sel then
      shape(out, TEXT, '00', '', function(a) rrect(a, x1 + 16, y, x2 - 16, y + row_h - 8, 16) end)
    end
    local col = i == menu.sel and '120F0E' or TEXT
    text(out, 4, x1 + 44, y + (row_h - 8) / 2, 30, col, esc(it.label), i == menu.sel and '\\b1' or '')
    if it.value then
      text(out, 6, x2 - 44, y + (row_h - 8) / 2, 28, i == menu.sel and '120F0E' or DIM, esc(it.value))
    elseif it.on then
      text(out, 6, x2 - 44, y + (row_h - 8) / 2, 30, i == menu.sel and '120F0E' or ACCENT, '✓', '\\b1')
    end
  end
end

-- ---------- pause screen: details and cast ----------

local function wrap(text, width, max_lines)
  local lines, line = {}, ''
  for word in tostring(text or ''):gmatch('%S+') do
    if #line + #word + 1 > width and line ~= '' then
      lines[#lines + 1] = line
      line = word
      if #lines == max_lines then
        lines[#lines] = lines[#lines] .. '…'
        return lines
      end
    else
      line = (line == '' and word) or (line .. ' ' .. word)
    end
  end
  if line ~= '' and #lines < max_lines then lines[#lines + 1] = line end
  return lines
end

-- Where the cast row sits (ASS units, 1920×1080) and the photo size in screen pixels.
local function cast_layout()
  local d = mp.get_property_native('osd-dimensions') or {}
  local oh = (d.h and d.h > 0) and d.h or 1080
  local scale = oh / 1080
  local px = oh >= 1500 and 240 or 120
  return scale, px, px / scale
end

local function faces_off()
  for _, id in ipairs(faces_up) do mp.commandv('overlay-remove', tostring(id)) end
  faces_up = {}
end

local function faces_on()
  faces_off()
  local info = extras.info
  if not info or not info.cast then return end
  local scale, px, size = cast_layout()
  for i, c in ipairs(info.cast) do
    if c.face then
      local file = c.face .. '-' .. px .. '.bgra'
      local f = io.open(file, 'rb')
      if f then
        f:close()
        local x = math.floor((X1 + (i - 1) * 190 + (170 - size) / 2) * scale)
        local y = math.floor(690 * scale)
        mp.commandv('overlay-add', tostring(i), tostring(x), tostring(y), file, '0', 'bgra',
          tostring(px), tostring(px), tostring(px * 4))
        faces_up[#faces_up + 1] = i
      end
    end
  end
end

local function draw_pause_info(out)
  local info = extras.info
  -- A soft shade on the left so the text reads over any picture.
  shape(out, '000000', '50', '\\blur160', function(a) a:rect_cw(-300, -200, 1250, H + 200) end)
  local y = 170
  if info.meta and info.meta ~= '' then
    text(out, 7, X1, y, 30, DIM, esc(info.meta))
    y = y + 50
  end
  text(out, 7, X1, y, 66, TEXT, esc(info.title), '\\b1')
  y = y + 90
  if info.subtitle and info.subtitle ~= '' then
    text(out, 7, X1, y, 36, TEXT, esc(info.subtitle))
    y = y + 60
  end
  for _, l in ipairs(wrap(info.overview, 64, 3)) do
    text(out, 7, X1, y, 30, DIM, esc(l))
    y = y + 42
  end
  local dur, pos = duration(), position()
  if dur and dur > 0 then
    local speed = mp.get_property_number('speed') or 1
    local ends = os.time() + math.floor((dur - pos) / speed)
    local hm = os.date('%I:%M %p', ends):gsub('^0', '')
    text(out, 7, X1, y + 18, 30, TEXT, 'Ends at ' .. hm, '\\b1')
  end
  if info.cast and #info.cast > 0 then
    local _, _, size = cast_layout()
    for i, c in ipairs(info.cast) do
      local cx = X1 + (i - 1) * 190 + 85
      if not c.face then -- no photo: an initial in a circle
        shape(out, '3A3430', '00', '', function(a) rrect(a, cx - size / 2, 690, cx + size / 2, 690 + size, size / 2) end)
        text(out, 5, cx, 690 + size / 2, 48, TEXT, esc(c.name:sub(1, 1)), '\\b1')
      end
      text(out, 8, cx, 690 + size + 14, 24, TEXT, esc(c.name), '\\b1\\q2')
      if c.role and c.role ~= '' then text(out, 8, cx, 690 + size + 46, 22, DIM, esc(c.role), '\\q2') end
    end
  end
end

local function hide_pause_info()
  if pause_timer then pause_timer:kill(); pause_timer = nil end
  if pause_info then
    pause_info = false
    faces_off()
  end
end

local function draw_pause_badge(out)
  -- Big round play/pause badge in the middle while paused.
  local cx, cy, r = W / 2, H / 2, 64
  shape(out, '000000', '60', '', function(a)
    local k = r * 0.5523
    a:move_to(cx, cy - r)
    a:bezier_curve(cx + k, cy - r, cx + r, cy - k, cx + r, cy)
    a:bezier_curve(cx + r, cy + k, cx + k, cy + r, cx, cy + r)
    a:bezier_curve(cx - k, cy + r, cx - r, cy + k, cx - r, cy)
    a:bezier_curve(cx - r, cy - k, cx - k, cy - r, cx, cy - r)
  end)
  shape(out, TEXT, '00', '', function(a) -- a play triangle: OK resumes
    a:move_to(cx - 18, cy - 28)
    a:line_to(cx + 30, cy)
    a:line_to(cx - 18, cy + 28)
  end)
end

-- Subtitles move up while the controls are on screen, so they never sit under the bar.
local sub_margin = mp.get_property_number('sub-margin-y') or 22
local lifted = false
local function lift_subs(on)
  if on == lifted then return end
  lifted = on
  mp.set_property_number('sub-margin-y', on and 230 or sub_margin)
end

local function render()
  lift_subs(visible or pending ~= nil)
  local out = {}
  local dur = duration()
  local pos = position()

  if visible or pending or menu then
    -- Bottom gradient: a big soft-edged black band.
    shape(out, '000000', '48', '\\blur90', function(a) a:rect_cw(-200, 760, W + 200, H + 200) end)
  end

  if visible or pending then
    local title = mp.get_property('media-title') or ''
    if not pending and not pause_info then -- the pause screen already says what this is
      text(out, 1, X1, BAR_Y - 44, 46, TEXT, esc(title), '\\b1')
    end

    -- Progress bar: track, buffered, played, and a knob.
    local frac = (dur and dur > 0) and math.max(0, math.min(1, pos / dur)) or 0
    local px = X1 + (X2 - X1) * frac
    local h = pending and 5 or 3
    shape(out, TEXT, 'B0', '', function(a) rrect(a, X1, BAR_Y - h, X2, BAR_Y + h, h) end)
    local cache = mp.get_property_number('demuxer-cache-time')
    if dur and dur > 0 and cache and cache > pos then
      local cx = X1 + (X2 - X1) * math.min(1, cache / dur)
      shape(out, TEXT, '90', '', function(a) rrect(a, px, BAR_Y - h, cx, BAR_Y + h, h) end)
    end
    if px > X1 + 1 then
      shape(out, TEXT, '00', '', function(a) rrect(a, X1, BAR_Y - h, px, BAR_Y + h, h) end)
    end
    local kr = pending and 14 or 10
    shape(out, TEXT, '00', '', function(a) rrect(a, px - kr, BAR_Y - kr, px + kr, BAR_Y + kr, kr) end)

    -- Elapsed and total under the bar.
    local live = not dur or dur <= 0
    text(out, 7, X1, BAR_Y + 26, 30, TEXT, fmt(pos), '\\b1')
    text(out, 9, X2, BAR_Y + 26, 30, DIM, live and 'Live' or fmt(dur))

    if pending then
      -- The time you'll land on, in a bubble above the knob, plus how far you've skipped.
      local label = fmt(pos)
      local bw, bh = 40 + #label * 19, 58
      local bx = math.max(X1, math.min(X2 - bw, px - bw / 2))
      shape(out, TEXT, '00', '', function(a) rrect(a, bx, BAR_Y - 34 - bh, bx + bw, BAR_Y - 34, 14) end)
      text(out, 5, bx + bw / 2, BAR_Y - 34 - bh / 2, 32, '120F0E', label, '\\b1')
      local d = pending.delta
      local sign = d >= 0 and '+' or '−'
      text(out, 7, X1 + 130, BAR_Y + 26, 30, ACCENT, sign .. fmt(math.abs(d)), '\\b1')
    end

    if mp.get_property_bool('paused-for-cache') then
      text(out, 5, W / 2, H / 2, 34, TEXT, 'Loading…', '\\b1')
    elseif paused() and not pending and not menu and not pause_info then
      draw_pause_badge(out)
    end
  end

  if pause_info and not menu and not pending and not upnext then draw_pause_info(out) end

  if extras.together and (visible or paused()) then
    local label = together_n > 1 and ('Watching together · ' .. together_n) or 'Watching together'
    local bw = 60 + #label * 15
    shape(out, '000000', '60', '', function(a) rrect(a, X2 - bw, 60, X2, 116, 28) end)
    text(out, 5, X2 - bw / 2, 88, 26, TEXT, label, '\\b1')
  end

  if menu then draw_menu(out) end

  -- "Skip intro": a pill on the right, above where the progress bar sits.
  local k = not menu and not upnext and current_skip()
  if k then
    local label = k.label or 'Skip intro'
    local bw, bh = 72 + #label * 17, 76
    local x2, y2 = X2, BAR_Y - 110
    shape(out, '000000', '70', '\\blur30', function(a) rrect(a, x2 - bw - 10, y2 - bh - 4, x2 + 10, y2 + 16, 40) end)
    shape(out, TEXT, '00', '', function(a) rrect(a, x2 - bw, y2 - bh, x2, y2, 38) end)
    text(out, 5, x2 - bw / 2, y2 - bh / 2, 32, '120F0E', esc(label), '\\b1')
  end

  -- Up next: a card with the next episode and a countdown bar.
  if upnext and not menu then
    local cw, ch = 620, 230
    local x1, y1 = X2 - cw, BAR_Y - 140 - ch
    shape(out, '000000', '50', '\\blur40', function(a) rrect(a, x1 - 20, y1 - 20, x1 + cw + 20, y1 + ch + 20, 40) end)
    shape(out, '1E1A17', '08', '', function(a) rrect(a, x1, y1, x1 + cw, y1 + ch, 26) end)
    text(out, 7, x1 + 36, y1 + 30, 24, ACCENT, 'UP NEXT', '\\b1\\fsp3')
    text(out, 7, x1 + 36, y1 + 66, 28, DIM, esc(extras.next.subtitle or ''))
    text(out, 7, x1 + 36, y1 + 102, 38, TEXT, esc(extras.next.title or ''), '\\b1\\q2')
    local n = math.max(0, math.ceil(upnext.left))
    text(out, 1, x1 + 36, y1 + ch - 30, 26, DIM, 'OK  Play now   ·   Back  Keep watching')
    text(out, 3, x1 + cw - 36, y1 + ch - 30, 26, TEXT, paused() and 'Paused' or ('in ' .. n .. ' s'), '\\b1')
    local frac = 1 - upnext.left / UPNEXT_SECONDS
    shape(out, TEXT, 'C0', '', function(a) rrect(a, x1 + 26, y1 + ch - 12, x1 + cw - 26, y1 + ch - 6, 3) end)
    shape(out, ACCENT, '00', '', function(a) rrect(a, x1 + 26, y1 + ch - 12, x1 + 26 + (cw - 52) * frac, y1 + ch - 6, 3) end)
  end

  ov.data = table.concat(out, '\n')
  ov:update()
end

-- ---------- showing and hiding ----------

local function schedule_hide()
  if hide_timer then hide_timer:kill() end
  if paused() or menu then return end -- stays up while paused or in the menu
  hide_timer = mp.add_timeout(HIDE_AFTER, function()
    if pending or menu then return end
    visible = false
    render()
  end)
end

local function show()
  visible = true
  render()
  schedule_hide()
end

-- ---------- skipping ----------

-- Watching together (Jellyfin SyncPlay): the viewer's pause, play and seek go to the group
-- through hearthd, which applies them here and everywhere at the same moment.
local function together(...) mp.commandv('script-message', 'hearth-sync', ...) end

local function set_pause(p)
  if extras.together then return together(p and 'pause' or 'unpause') end
  mp.set_property_bool('pause', p)
end

local function commit()
  if not pending then return end
  local target = pending.base + pending.delta
  pending = nil
  if extras.together then
    together('seek', tostring(target))
  else
    mp.commandv('seek', tostring(target), 'absolute+exact')
  end
  show()
end

local function skip(by)
  if menu then return end
  local dur = duration()
  if not pending then
    pending = { base = mp.get_property_number('time-pos') or 0, delta = 0 }
  end
  local d = pending.delta + by
  local target = pending.base + d
  if target < 0 then d = -pending.base end
  if dur and dur > 0 and target > dur - 1 then d = dur - 1 - pending.base end
  pending.delta = d
  visible = true
  if hide_timer then hide_timer:kill() end
  if commit_timer then commit_timer:kill() end
  commit_timer = mp.add_timeout(COMMIT_AFTER, commit)
  render()
end

-- ---------- menu ----------

-- Language codes as people say them ("eng" → English).
local LANGS = {
  eng = 'English', en = 'English', spa = 'Spanish', es = 'Spanish', fre = 'French', fra = 'French',
  fr = 'French', ger = 'German', deu = 'German', de = 'German', ita = 'Italian', it = 'Italian',
  por = 'Portuguese', pt = 'Portuguese', jpn = 'Japanese', ja = 'Japanese', kor = 'Korean',
  ko = 'Korean', chi = 'Chinese', zho = 'Chinese', zh = 'Chinese', rus = 'Russian', ru = 'Russian',
  ara = 'Arabic', ar = 'Arabic', hin = 'Hindi', hi = 'Hindi', dut = 'Dutch', nld = 'Dutch',
  nl = 'Dutch', swe = 'Swedish', sv = 'Swedish', nor = 'Norwegian', no = 'Norwegian',
  dan = 'Danish', da = 'Danish', fin = 'Finnish', fi = 'Finnish', pol = 'Polish', pl = 'Polish',
  tur = 'Turkish', tr = 'Turkish', gre = 'Greek', ell = 'Greek', heb = 'Hebrew', tha = 'Thai',
  vie = 'Vietnamese', ind = 'Indonesian', ukr = 'Ukrainian', cze = 'Czech', ces = 'Czech',
  hun = 'Hungarian', rum = 'Romanian', ron = 'Romanian',
}

local function track_name(t)
  local lang = t.lang and (LANGS[t.lang:lower()] or t.lang) or nil
  local name = t.title or lang or ('Track ' .. t.id)
  if t.title and lang and not t.title:lower():find(lang:lower(), 1, true)
     and not t.title:lower():find((t.lang or ''):lower(), 1, true) then
    name = t.title .. ' · ' .. lang
  end
  if t.forced then name = name .. ' (forced)' end
  if t.external then name = name .. ' (file)' end
  return name
end

local function track_items(kind)
  local items = {}
  local tracks = mp.get_property_native('track-list') or {}
  local cur = mp.get_property(kind == 'sub' and 'sid' or 'aid')
  if kind == 'sub' then
    items[#items + 1] = { label = 'Off', on = cur == 'no', run = function() mp.set_property('sid', 'no') end }
  end
  for _, t in ipairs(tracks) do
    if t.type == kind then
      local name = track_name(t)
      local id = t.id
      items[#items + 1] = {
        label = name,
        on = t.selected,
        run = function() mp.set_property_number(kind == 'sub' and 'sid' or 'aid', id) end,
      }
    end
  end
  return items
end

local function current_track(kind)
  for _, t in ipairs(mp.get_property_native('track-list') or {}) do
    if t.type == kind and t.selected then return track_name(t) end
  end
  return kind == 'sub' and 'Off' or '—'
end

local open_main

local function open_list(title, items)
  local sel = 1
  for i, it in ipairs(items) do if it.on then sel = i end end
  menu = { title = title, items = items, sel = sel }
  render()
end

open_main = function()
  hide_pause_info()
  local speed = mp.get_property_number('speed') or 1
  menu = {
    title = 'Playback',
    sel = 1,
    items = {
      { label = 'Subtitles', value = current_track('sub'), run = function() open_list('Subtitles', track_items('sub')) return true end },
      { label = 'Audio', value = current_track('audio'), run = function() open_list('Audio', track_items('audio')) return true end },
      { label = 'Speed', value = (speed == 1 and 'Normal' or (speed .. '×')), run = function()
          local items = {}
          for _, s in ipairs({ 0.5, 0.75, 1, 1.25, 1.5, 2 }) do
            items[#items + 1] = { label = s == 1 and 'Normal' or (s .. '×'), on = math.abs(speed - s) < 0.01,
              run = function() mp.set_property_number('speed', s) end }
          end
          open_list('Speed', items)
          return true
        end },
    },
  }
  if extras.move then -- other Hearth TVs are linked
    table.insert(menu.items, { label = 'Move to another TV', run = function()
      -- hearthd asks which TV, and it carries on there from this exact second.
      local f = io.open(opts.extras .. '.move', 'w')
      if f then f:write(tostring(mp.get_property_number('time-pos') or 0)); f:close() end
      mp.commandv('quit', '43')
      return true
    end })
  end
  if hide_timer then hide_timer:kill() end
  visible = true
  render()
end

local function close_menu()
  menu = nil
  show()
end

local function menu_key(k)
  if k == 'up' then menu.sel = math.max(1, menu.sel - 1)
  elseif k == 'down' then menu.sel = math.min(#menu.items, menu.sel + 1)
  elseif k == 'ok' then
    local it = menu.items[menu.sel]
    -- Main menu entries open a list (and return true); picking from a list goes back up.
    if it and it.run and not it.run() then return open_main() end
    return
  elseif k == 'back' or k == 'left' then
    if menu.title ~= 'Playback' then open_main() else close_menu() end
    return
  end
  render()
end

-- ---------- keys (input.conf maps the remote onto these) ----------

-- Keys arrive as `script-message hearth <key>` from input.conf: plain commands like this
-- work the same from a real keyboard, an IR remote and mpv's IPC (script-binding didn't
-- reach the script from real keys on Debian's mpv 0.40).
local handlers = {}
local function bind(name, fn) handlers[name] = fn end
mp.register_script_message('hearth', function(key)
  local fn = handlers[key]
  if fn then fn() end
end)

bind('left', function() if menu then menu_key('left') else skip(-10) end end)
bind('right', function() if menu then return end skip(10) end)
bind('rewind', function() skip(-30) end)
bind('forward', function() skip(30) end)
bind('up', function() if menu then menu_key('up') else show() end end)
bind('down', function()
  if menu then menu_key('down')
  elseif visible then open_main()
  else show() end
end)
bind('menu', function() if menu then close_menu() else open_main() end end)
local function play_next()
  mp.commandv('quit', '42') -- hearthd starts the next episode
end

bind('ok', function()
  if menu then return menu_key('ok') end
  if pending then return commit() end
  if upnext then return play_next() end
  local k = current_skip()
  if k then
    if extras.together then return together('seek', tostring(k['end'])) end
    mp.commandv('seek', tostring(k['end']), 'absolute+exact')
    return
  end
  set_pause(not paused())
end)
bind('playpause', function() set_pause(not paused()) end)
bind('play', function() set_pause(false) end)
bind('pause', function() set_pause(true) end)
-- hearthd tells the overlay how many are watching together.
mp.register_script_message('hearth-together', function(n)
  together_n = tonumber(n) or 0
  render()
end)
bind('back', function()
  if menu then return menu_key('back') end
  if upnext then
    upnext, upnext_dismissed = nil, true
    return render()
  end
  if pending then
    pending = nil
    if commit_timer then commit_timer:kill() end
    return show()
  end
  mp.command('quit-watch-later')
end)

-- ---------- reacting to the player ----------

mp.observe_property('pause', 'bool', function(_, p)
  hide_pause_info()
  if p and extras.info then
    -- Paused for a moment (not just a quick tap): show what this is and who's in it.
    pause_timer = mp.add_timeout(1.2, function()
      pause_timer = nil
      if paused() and not menu and not pending and not upnext then
        pause_info = true
        faces_on()
        render()
      end
    end)
  end
  if p then
    visible = true
    if hide_timer then hide_timer:kill() end
    render()
  else
    show()
  end
end)
mp.observe_property('paused-for-cache', 'bool', function() if visible then render() end end)
mp.register_event('file-loaded', show)
mp.register_event('seek', function() if visible then render() end end)
mp.register_event('shutdown', faces_off)

-- Keep the clock under the bar ticking while it's up, and run the skip / up-next logic.
local last_skip = nil
local TICK = 0.25
mp.add_periodic_timer(TICK, function()
  local changed = false
  local k = current_skip()
  if k ~= last_skip then last_skip, changed = k, true end

  local at = upnext_at()
  local pos = mp.get_property_number('time-pos') or 0
  if at and pos < at - 1 then
    upnext_dismissed = false -- seeked back before the credits: offer it again later
    if upnext then upnext, changed = nil, true end
  elseif at and pos >= at and not upnext and not upnext_dismissed and not pending then
    upnext, changed = { left = UPNEXT_SECONDS }, true
  end
  if upnext and not paused() and not menu then
    upnext.left = upnext.left - TICK
    changed = true
    if upnext.left <= 0 then return play_next() end
  end

  if changed or (visible and not pending) then render() end
end)

-- The episode ended during the countdown: go straight on to the next one.
mp.add_hook('on_after_end_file', 50, function()
  if upnext and not upnext_dismissed then play_next() end
end)
