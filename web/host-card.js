// nina-host-card: the host plugin's card (cards.json: on her Home page one line, the machine's temperature and its
// limit, in a warning style at or over it; on her Settings, with settings: true, the limit, the period, the sensor and
// the sensors it sees). It extends her card frame (window.Nina from nina-cards.js) and talks to the plugin's own
// module through her panel: plugin_call to its /ui/..., its state back as plugin events
// ({"ev": "plugin", "plugin": "host", "event": "host_state", ...}).
await customElements.whenDefined("nina-whatsapp-card"); // nina-cards.js loaded: window.Nina is there
const { Base, api, stream } = window.Nina;
const call = (path, body) => api("/api/do", { action: "plugin_call", arg: JSON.stringify({ plugin: "host", path, body: body || {} }) });
const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
const deg = (v) => `${Number(v).toFixed(1)} °C`;
const hhmm = (s) => new Date(s * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });

class NinaHostCard extends Base {
  get css() {
    return `
      .zones { display: flex; flex-direction: column; gap: 4px; margin: 6px 0; max-height: 40vh; overflow-y: auto; }
      .z { display: flex; align-items: center; gap: 10px; background: rgba(0,0,0,.35); border-radius: 10px; padding: 6px 12px; }
      .z .n { flex: 1; min-width: 0; } .z .t { min-width: 4.5em; text-align: right; } .z.chosen .n { font-weight: 600; }
      .z.over { background: rgba(180,40,30,.55); }
      ha-card.over .title { color: #f0a08a; } ha-card.over .sub b { color: #f0a08a; }
      .row input:not([type=checkbox]) { width: 90px; flex: none; } /* its numbers; Supervise is her sheet's switch */ .row select { flex: 1; } .row .u { opacity: .75; }
      .phone .n { flex: 1; } .pairing { display: flex; flex-direction: column; align-items: center; gap: 6px; margin: 6px 0; }
      .pairing[hidden] { display: none; }
      .pairing img { width: 220px; height: 220px; image-rendering: pixelated; background: #fff; padding: 8px; border-radius: 8px; }
      .pairing .ptext { word-break: break-all; font-size: .8em; opacity: .8; }
      .msg { min-height: 1.2em; } .err { color: #f0a08a; } h4 { margin: 10px 0 2px; font-weight: 600; font-size: .95em; }`;
  }
  setConfig(c) {
    this.c = c || {};
    if (this.root) return;
    const set = !!this.c.settings;
    const el = this.frame("weather", 2, "mdi:thermometer-alert", "This machine",
      set ? "how warm the machine Nina runs on is (each sensor averaged over 5 s), where she warns and where the machine stops her" : "");
    el.innerHTML = set ? `
      <div class="row"><label>Supervise</label><input class="sup" type="checkbox"><span class="u">watch its temperature: for a machine with no protection of its own (a Raspberry Pi); a PC or laptop protects itself</span></div>
      <div class="row"><label>Warn at</label><input class="limit" type="number" min="30" max="120" step="0.5"><span class="u">°C: she says so (a Raspberry Pi 4 slows itself down at 80)</span></div>
      <div class="row"><label>Stop at</label><input class="stop" type="number" min="30" max="120" step="0.5"><span class="u">°C: the machine's guard stops her (above the warning)</span></div>
      <div class="row"><label>Every</label><input class="every" type="number" min="5" step="1"><span class="u">seconds between readings</span></div>
      <div class="row"><label>Sensor</label><select class="zone"></select></div>
      <div class="row"><button class="save">Save</button><button class="ghost read">Read now</button></div>
      <div class="note msg sm"></div>
      <h4>Its sensors</h4><div class="zones"></div>
      <h4>The owner's phone</h4>
      <div class="note">A phone with Nina Pocket paired here is this place's owner: while it is near, her rules may take
        its owner's presence as their approval. Pair it here, then scan the code with Nina Pocket.</div>
      <div class="zones phones"></div>
      <div class="row"><label>Phone</label><input class="pname" maxlength="40" placeholder="whose phone"><button class="pair">Pair</button></div>
      <div class="pairing" hidden><img class="qr" alt="pairing code"><div class="ptext"></div><button class="paired">Done</button></div>
      <div class="note nmsg"></div>` : `<div class="note msg sm"></div>`;
    if (set) {
      const q = (x) => this.root.querySelector(x);
      q(".save").addEventListener("click", () => this.act("saving…", "/ui/settings",
        { supervise: q(".sup").checked ? "true" : "false", limit: q(".limit").value.trim(), stop: q(".stop").value.trim(), every: q(".every").value.trim(), zone: q(".zone").value }, () => (this.filled = false)));
      q(".read").addEventListener("click", () => this.act("reading…", "/ui/read"));
      q(".pair").addEventListener("click", () => this.act("pairing…", "/ui/pair", { name: q(".pname").value.trim() }, () => (q(".pname").value = "")));
      q(".paired").addEventListener("click", () => this.act("", "/ui/paired"));
    }
  }
  // on her Home page: one row (its head: the reading and its limit); on her Settings: the form and the sensors
  getCardSize() { return this.c?.settings ? 4 : 1; }
  async act(wait, path, body, done) {
    const where = this.root.querySelector(".sm");
    where.classList.remove("err"); where.textContent = wait;
    const r = await call(path, body).catch((e) => ({ error: String(e) }));
    if (r.error) { where.classList.add("err"); where.textContent = r.error; return; }
    where.textContent = ""; done?.();
  }
  connectedCallback() {
    if (this.listening) return;
    this.listening = true;
    stream().addEventListener("ev", (m) => { const e = JSON.parse(m.data); if (e.ev === "plugin" && e.plugin === "host" && e.event === "host_state") this.take(e);
      if (e.ev === "plugin" && e.plugin === "host" && e.event === "host_pairing") this.pairing(e); });
    call("/ui/state").then((r) => { if (r.error) this.root.querySelector(".sub").textContent = "the host plugin is not running: " + r.error; });
  }
  // a pairing being shown: its QR code for Nina Pocket to scan, and its text to paste; closed with Done
  pairing(e) {
    const box = this.root.querySelector(".pairing");
    if (!box) return;
    const d = e.data || e;
    box.hidden = !d.text;
    this.root.querySelector(".qr").src = d.qr || "";
    this.root.querySelector(".qr").hidden = !d.qr;
    this.root.querySelector(".ptext").textContent = d.text || "";
  }
  phones(st) {
    const q = (x) => this.root.querySelector(x), box = q(".phones");
    box.replaceChildren();
    for (const ph of st.phones || []) {
      const d = document.createElement("div");
      d.className = "z phone";
      const seen = ph.seen ? `heard ${hhmm(ph.seen)} (${ph.rssi} dBm)` : "not heard yet";
      d.innerHTML = `<div class="n">${esc(ph.name)}</div><div class="t">${seen}</div><button class="ghost">Remove</button>`;
      d.querySelector("button").addEventListener("click", () => this.act("removing…", "/ui/unpair", { name: ph.name }));
      box.append(d);
    }
    if (!(st.phones || []).length) box.innerHTML = `<div class="note">no phone paired: the machine does not listen for one</div>`;
    q(".nmsg").textContent = st.near_error ? "now: " + st.near_error : `near: heard at ${st.near_dbm} dBm or stronger · this place: ${st.place}`;
    if (!st.pairing) this.pairing({});
  }
  take(st) {
    const q = (x) => this.root.querySelector(x), set = !!this.c.settings;
    const has = st.celsius != null, over = has && !!st.over, stopping = has && !!st.stopping;
    q("ha-card").classList.toggle("over", over);
    if (!set) { // her Home page: one line, its head
      q(".content").style.display = "none";
      q(".title").textContent = has ? `This machine: ${deg(st.celsius)} (warns at ${+st.limit} °C)` : "This machine";
      q(".sub").innerHTML = has
        ? (stopping ? "<b>at its stop temperature</b> · " : over ? "<b>at or over its warning</b> · " : "") + `${esc(st.zone)}${st.at ? " · read " + hhmm(st.at) : ""}${st.error ? " · now: " + esc(st.error) : ""}`
        : esc(st.error || "not read yet");
      return;
    }
    q(".sub").innerHTML = !st.supervise ? "its temperature is not supervised" : has ? `${deg(st.celsius)} (${esc(st.zone)}), warns at ${+st.limit} °C, stops at ${+st.stop} °C${stopping ? " · <b>at its stop temperature</b>" : over ? " · <b>at or over the warning</b>" : ""}`
      : esc(st.error || "not read yet");
    const sel = q(".zone");
    const zones = [...new Set((st.zones || []).map((z) => z.name))].sort();
    if (st.setting && !zones.includes(st.setting)) zones.push(st.setting);
    const key = zones.join("\n");
    if (!this.filled || key !== this.zkey) { // its choices again only when the sensors change (the person's pick kept)
      this.zkey = key;
      const keep = this.filled ? sel.value : st.setting || "";
      sel.replaceChildren();
      for (const [v, label] of [["", "the warmest"], ...zones.map((z) => [z, z])]) {
        const o = document.createElement("option"); o.value = v; o.textContent = label; o.selected = v === keep; sel.append(o);
      }
    }
    if (!this.filled) { q(".sup").checked = !!st.supervise; q(".limit").value = st.limit; q(".stop").value = st.stop; q(".every").value = st.every; this.filled = true; }
    if (st.missing) { q(".sm").classList.add("err"); q(".sm").textContent = `no sensor "${st.missing}" on this machine now: the warmest is told instead`; }
    this.phones(st);
    const box = q(".zones:not(.phones)"); box.replaceChildren();
    if (!(st.zones || []).length) { box.innerHTML = `<div class="note">${esc(st.error || "none read yet")}</div>`; return; }
    for (const z of st.zones) {
      const d = document.createElement("div");
      d.className = "z" + (z.name === st.zone ? " chosen" : "") + (z.celsius >= st.limit ? " over" : "");
      d.innerHTML = `<div class="n">${esc(z.name)}</div><div class="t">${deg(z.celsius)}</div>`;
      box.append(d);
    }
  }
}
customElements.define("nina-host-card", NinaHostCard);
