(() => {
  let colorProbe = null;
  function cssColor(name, fallback) {
    if (!colorProbe) {
      colorProbe = document.createElement('span');
      colorProbe.hidden = true;
      document.body.appendChild(colorProbe);
    }
    colorProbe.style.color = `var(${name}, ${fallback})`;
    const resolved = getComputedStyle(colorProbe).color.trim();
    return resolved || fallback;
  }

  function prepCanvas(canvas) {
    const dpr = Math.max(window.devicePixelRatio || 1, 1);
    const rect = canvas.getBoundingClientRect();
    const w = Math.max(Math.floor(rect.width), 240);
    const h = Math.max(Math.floor(rect.height), 180);
    if (canvas.width !== Math.floor(w * dpr) || canvas.height !== Math.floor(h * dpr)) {
      canvas.width = Math.floor(w * dpr);
      canvas.height = Math.floor(h * dpr);
    }
    const ctx = canvas.getContext('2d');
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);
    return { ctx, w, h };
  }

  function drawEmpty(ctx, w, h, muted) {
    ctx.fillStyle = muted;
    ctx.font = '12px ui-sans-serif, system-ui, sans-serif';
    ctx.textAlign = 'center';
    ctx.fillText('No telemetry buckets in current filter', w / 2, h / 2);
  }

  function drawGrid(ctx, pad, plotW, plotH, maxVal, border, muted, suffix) {
    ctx.strokeStyle = border;
    ctx.fillStyle = muted;
    ctx.lineWidth = 1;
    ctx.font = '10px ui-monospace, monospace';
    ctx.textAlign = 'right';
    for (let i = 0; i <= 4; i++) {
      const y = pad.top + plotH - (plotH * i) / 4;
      ctx.beginPath();
      ctx.moveTo(pad.left, y);
      ctx.lineTo(pad.left + plotW, y);
      ctx.stroke();
      const v = (maxVal * i) / 4;
      const lbl = suffix === 'ms' ? v.toFixed(v < 1 ? 2 : 1) + 'ms' : String(Math.round(v));
      ctx.fillText(lbl, pad.left - 6, y + 3);
    }
  }

  function drawXLabels(ctx, series, pad, plotW, h, muted) {
    ctx.fillStyle = muted;
    ctx.font = '10px ui-monospace, monospace';
    ctx.textAlign = 'center';
    const step = Math.max(1, Math.ceil(series.length / 6));
    series.forEach((pt, idx) => {
      if (idx % step !== 0 && idx !== series.length - 1) return;
      const x = pad.left + (plotW * (idx + 0.5)) / series.length;
      ctx.fillText(pt.label || '', x, h - 8);
    });
  }

  function drawThroughput(canvas, series) {
    if (!canvas) return;
    const { ctx, w, h } = prepCanvas(canvas);
    const border = cssColor('--border', '#334155');
    const muted = cssColor('--muted', '#94a3b8');
    const ok = cssColor('--ok', '#34d399');
    const deny = cssColor('--deny', '#f87171');
    if (!series || series.length === 0) return drawEmpty(ctx, w, h, muted);

    const pad = { top: 12, right: 12, bottom: 26, left: 42 };
    const plotW = w - pad.left - pad.right;
    const plotH = h - pad.top - pad.bottom;
    const maxVal = Math.max(1, ...series.map((s) => (s.allow || 0) + (s.interventions || 0)));
    drawGrid(ctx, pad, plotW, plotH, maxVal, border, muted, '');

    const barSlot = plotW / series.length;
    const barW = Math.max(4, Math.min(26, barSlot * 0.68));
    series.forEach((s, idx) => {
      const x = pad.left + idx * barSlot + (barSlot - barW) / 2;
      const allowH = ((s.allow || 0) / maxVal) * plotH;
      const hitH = ((s.interventions || 0) / maxVal) * plotH;
      ctx.fillStyle = ok;
      ctx.fillRect(x, pad.top + plotH - allowH, barW, allowH);
      if (hitH > 0) {
        ctx.fillStyle = deny;
        ctx.fillRect(x, pad.top + plotH - allowH - hitH, barW, Math.max(hitH, 2));
      }
    });
    drawXLabels(ctx, series, pad, plotW, h, muted);
  }

  function drawLatency(canvas, series) {
    if (!canvas) return;
    const { ctx, w, h } = prepCanvas(canvas);
    const border = cssColor('--border', '#334155');
    const muted = cssColor('--muted', '#94a3b8');
    const p50Col = cssColor('--accent', '#38bdf8');
    const p95Col = cssColor('--warn', '#fbbf24');
    if (!series || series.length === 0) return drawEmpty(ctx, w, h, muted);

    const pad = { top: 12, right: 12, bottom: 26, left: 52 };
    const plotW = w - pad.left - pad.right;
    const plotH = h - pad.top - pad.bottom;
    const maxVal = Math.max(0.1, ...series.map((s) => s.p95_ms || 0)) * 1.1;
    drawGrid(ctx, pad, plotW, plotH, maxVal, border, muted, 'ms');

    const drawLine = (key, color) => {
      if (series.length === 1) {
        const x = pad.left + plotW / 2;
        const y = pad.top + plotH - ((series[0][key] || 0) / maxVal) * plotH;
        ctx.fillStyle = color;
        ctx.beginPath();
        ctx.arc(x, y, 3, 0, Math.PI * 2);
        ctx.fill();
        return;
      }
      ctx.strokeStyle = color;
      ctx.lineWidth = 2;
      ctx.beginPath();
      series.forEach((s, idx) => {
        const x = pad.left + (plotW * (idx + 0.5)) / series.length;
        const y = pad.top + plotH - ((s[key] || 0) / maxVal) * plotH;
        if (idx === 0) ctx.moveTo(x, y);
        else ctx.lineTo(x, y);
      });
      ctx.stroke();
    };
    drawLine('p95_ms', p95Col);
    drawLine('p50_ms', p50Col);
    drawXLabels(ctx, series, pad, plotW, h, muted);
  }

  window.OrchestrARCharts = { drawThroughput, drawLatency };
})();
