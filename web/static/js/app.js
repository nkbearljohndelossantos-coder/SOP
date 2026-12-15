// Mobile Sidebar Drawer
function toggleSidebar(force) {
  const sb = document.getElementById('sidebar');
  const bd = document.getElementById('sidebar-backdrop');
  if (!sb || !bd) return;
  const open = typeof force === 'boolean' ? force : !sb.classList.contains('open');
  sb.classList.toggle('open', open);
  bd.classList.toggle('open', open);
}

// =========================================================================
// Touch & Mouse HTML5 E-Signature Drawing Pad (Phone, Tablet & Desktop)
// =========================================================================
function initSignaturePad() {
  const canvas = document.getElementById('esign-canvas');
  if (!canvas) return;
  const ctx = canvas.getContext('2d');
  const hiddenInput = document.getElementById('signature-data-input');
  const clearBtn = document.getElementById('esign-clear');
  const undoBtn = document.getElementById('esign-undo');
  const lockForm = document.getElementById('profile-lock-form');
  const drawForm = document.getElementById('esign-draw-form');
  const fileInput = document.getElementById('signature-file-input');
  const colorSelect = document.getElementById('esign-color');

  let strokes = [];
  let currentStroke = [];
  let drawing = false;
  let inkColor = '#1442a8'; // Official NKB Royal Blue Ink

  function resizeCanvas() {
    const ratio = Math.max(window.devicePixelRatio || 1, 1);
    const rect = canvas.getBoundingClientRect();
    canvas.width = Math.max(300, Math.floor(rect.width * ratio));
    canvas.height = Math.floor(210 * ratio);
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    redraw();
  }

  function redraw() {
    const rect = canvas.getBoundingClientRect();
    ctx.clearRect(0, 0, rect.width, 210);
    ctx.lineCap = 'round';
    ctx.lineJoin = 'round';
    for (const stroke of strokes) {
      if (stroke.points.length === 0) continue;
      ctx.strokeStyle = stroke.color;
      ctx.lineWidth = 2.6;
      ctx.beginPath();
      ctx.moveTo(stroke.points[0].x, stroke.points[0].y);
      for (let i = 1; i < stroke.points.length; i++) {
        const prev = stroke.points[i - 1];
        const curr = stroke.points[i];
        const midX = (prev.x + curr.x) / 2;
        const midY = (prev.y + curr.y) / 2;
        ctx.quadraticCurveTo(prev.x, prev.y, midX, midY);
      }
      ctx.stroke();
    }
  }

  function getPoint(e) {
    const rect = canvas.getBoundingClientRect();
    const touch = e.touches && e.touches[0];
    const clientX = touch ? touch.clientX : e.clientX;
    const clientY = touch ? touch.clientY : e.clientY;
    return { x: clientX - rect.left, y: clientY - rect.top };
  }

  function startDraw(e) {
    e.preventDefault();
    drawing = true;
    const pt = getPoint(e);
    currentStroke = { color: inkColor, points: [pt, { x: pt.x + 0.1, y: pt.y + 0.1 }] };
    strokes.push(currentStroke);
    redraw();
  }

  function moveDraw(e) {
    if (!drawing) return;
    e.preventDefault();
    currentStroke.points.push(getPoint(e));
    redraw();
  }

  function endDraw(e) {
    if (!drawing) return;
    e.preventDefault();
    drawing = false;
    currentStroke = [];
  }

  canvas.addEventListener('pointerdown', startDraw);
  canvas.addEventListener('pointermove', moveDraw);
  window.addEventListener('pointerup', endDraw);
  canvas.addEventListener('touchstart', startDraw, { passive: false });
  canvas.addEventListener('touchmove', moveDraw, { passive: false });
  canvas.addEventListener('touchend', endDraw, { passive: false });

  if (colorSelect) {
    colorSelect.addEventListener('change', () => { inkColor = colorSelect.value; });
  }
  if (clearBtn) {
    clearBtn.addEventListener('click', () => { strokes = []; redraw(); });
  }
  if (undoBtn) {
    undoBtn.addEventListener('click', () => { strokes.pop(); redraw(); });
  }
  if (lockForm) {
    lockForm.addEventListener('submit', (e) => {
      // Check password match on registration form before locking/submitting
      const pw = document.getElementById('password');
      const cpw = document.getElementById('confirm_password');
      if (pw && cpw) {
        if (pw.value.length < 6) {
          e.preventDefault();
          alert('Password must be at least 6 characters.');
          pw.focus();
          return;
        }
        if (pw.value !== cpw.value) {
          e.preventDefault();
          alert('Password and Confirm Password do not match.');
          cpw.focus();
          return;
        }
      }

      const hasExisting = lockForm.dataset.hasSig === 'true';
      const hasFile = fileInput && fileInput.files && fileInput.files.length > 0;
      const hasDrawn = strokes.length > 0;

      if (!hasFile && hasDrawn) {
        hiddenInput.value = canvas.toDataURL('image/png');
      } else {
        hiddenInput.value = '';
      }

      if (!hasExisting && !hasFile && !hasDrawn) {
        e.preventDefault();
        alert('Please draw or upload your official E-Signature before saving and locking your profile.');
        return;
      }

      const ok = window.confirm(
        'Once saved, your Employee Number, Full Name, Position, and Email will be locked (Admin can unlock anytime). Your E-Signature can still be updated anytime. Continue?'
      );
      if (!ok) {
        e.preventDefault();
      }
    });
  }
  if (drawForm) {
    drawForm.addEventListener('submit', (e) => {
      if (strokes.length === 0) {
        e.preventDefault();
        alert('Please draw your signature on the pad first before saving.');
        return;
      }
      hiddenInput.value = canvas.toDataURL('image/png');
    });
  }

  resizeCanvas();
  window.addEventListener('resize', resizeCanvas);
}

// =========================================================================
// Approver Checklist Ordering & Target Department Checklist Styling
// =========================================================================
function initChecklists() {
  const orderInput = document.getElementById('approver-order-input');
  const approverChecks = document.querySelectorAll('.approver-check');
  let selectedOrder = [];

  function syncApproverOrder() {
    approverChecks.forEach(cb => {
      const card = cb.closest('.check-card');
      const badge = card ? card.querySelector('.order-badge') : null;
      const idx = selectedOrder.indexOf(cb.value);
      if (card) card.classList.toggle('checked', cb.checked);
      if (badge) {
        if (cb.checked && idx >= 0) {
          badge.textContent = '#' + (idx + 1);
          badge.classList.add('has-order');
        } else {
          badge.textContent = '';
          badge.classList.remove('has-order');
        }
      }
    });
    if (orderInput) {
      orderInput.value = selectedOrder.join(',');
    }
  }

  approverChecks.forEach(cb => {
    if (cb.checked && !selectedOrder.includes(cb.value)) {
      selectedOrder.push(cb.value);
    }
    cb.addEventListener('change', () => {
      if (cb.checked) {
        if (!selectedOrder.includes(cb.value)) selectedOrder.push(cb.value);
      } else {
        selectedOrder = selectedOrder.filter(v => v !== cb.value);
      }
      syncApproverOrder();
    });
  });
  syncApproverOrder();

  document.querySelectorAll('.dept-check, .user-check').forEach(cb => {
    const card = cb.closest('.check-card');
    if (card) card.classList.toggle('checked', cb.checked);
    cb.addEventListener('change', () => {
      if (card) card.classList.toggle('checked', cb.checked);
    });
  });

  // Final Approver Radio Cards
  const finalRadios = document.querySelectorAll('.final-approver-radio');
  function syncFinalApprover() {
    finalRadios.forEach(rb => {
      const card = rb.closest('.check-card');
      const badge = card ? card.querySelector('.order-badge') : null;
      if (card) card.classList.toggle('checked', rb.checked);
      if (badge) badge.classList.toggle('has-order', rb.checked);
    });
  }
  finalRadios.forEach(rb => rb.addEventListener('change', syncFinalApprover));
  syncFinalApprover();

  // PDF Signatory Layout Design Cards
  const signLayoutRadios = document.querySelectorAll('.sign-layout-radio');
  function syncSignLayout() {
    signLayoutRadios.forEach(rb => {
      const card = rb.closest('.sign-layout-card');
      if (card) card.classList.toggle('checked', rb.checked);
    });
  }
  signLayoutRadios.forEach(rb => rb.addEventListener('change', syncSignLayout));
  syncSignLayout();

  // Select All / Clear All Approvers
  const selAllBtn = document.getElementById('select-all-approvers');
  const clrAllBtn = document.getElementById('clear-all-approvers');
  if (selAllBtn) {
    selAllBtn.addEventListener('click', () => {
      approverChecks.forEach(cb => {
        if (!cb.checked) {
          cb.checked = true;
          if (!selectedOrder.includes(cb.value)) selectedOrder.push(cb.value);
        }
      });
      syncApproverOrder();
    });
  }
  if (clrAllBtn) {
    clrAllBtn.addEventListener('click', () => {
      selectedOrder = [];
      approverChecks.forEach(cb => { cb.checked = false; });
      syncApproverOrder();
    });
  }

  // Select All / Clear All Previous SOP Recipients
  const selPrevBtn = document.getElementById('select-all-prev-users');
  const clrPrevBtn = document.getElementById('clear-all-prev-users');
  if (selPrevBtn) {
    selPrevBtn.addEventListener('click', () => {
      document.querySelectorAll('.prev-user-check').forEach(cb => {
        cb.checked = true;
        cb.dispatchEvent(new Event('change'));
      });
    });
  }
  if (clrPrevBtn) {
    clrPrevBtn.addEventListener('click', () => {
      document.querySelectorAll('.prev-user-check').forEach(cb => {
        cb.checked = false;
        cb.dispatchEvent(new Event('change'));
      });
    });
  }
}

// =========================================================================
// File Dropzone Helper
// =========================================================================
function initDropzones() {
  document.querySelectorAll('.dropzone').forEach(zone => {
    const input = zone.querySelector('input[type="file"]');
    const nameEl = zone.querySelector('.dropzone-filename');
    if (!input) return;

    zone.addEventListener('click', () => input.click());
    zone.addEventListener('dragover', e => { e.preventDefault(); zone.classList.add('dragover'); });
    zone.addEventListener('dragleave', () => zone.classList.remove('dragover'));
    zone.addEventListener('drop', e => {
      e.preventDefault();
      zone.classList.remove('dragover');
      if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
        input.files = e.dataTransfer.files;
        if (nameEl) nameEl.textContent = e.dataTransfer.files[0].name;
      }
    });
    input.addEventListener('change', () => {
      if (input.files && input.files.length > 0 && nameEl) {
        nameEl.textContent = input.files[0].name;
      }
    });
  });
}

// =========================================================================
// Responsive Offline PDF.js Viewer (Phone, Tablet & Desktop)
// =========================================================================
function initPDFViewer() {
  const stage = document.getElementById('pdf-pages-stage');
  if (!stage) return;
  const pdfURL = stage.dataset.pdfUrl;
  if (!pdfURL || typeof pdfjsLib === 'undefined') return;

  pdfjsLib.GlobalWorkerOptions.workerSrc = '/static/vendor/pdf.worker.min.js';

  const pageInfo = document.getElementById('pdf-page-info');
  const zoomInBtn = document.getElementById('pdf-zoom-in');
  const zoomOutBtn = document.getElementById('pdf-zoom-out');
  const zoomFitBtn = document.getElementById('pdf-zoom-fit');

  let pdfDoc = null;
  let scale = 1.15;
  let rendering = false;

  async function renderAllPages() {
    if (!pdfDoc || rendering) return;
    rendering = true;
    stage.innerHTML = '';

    const containerW = Math.max(280, stage.clientWidth - 28);
    for (let num = 1; num <= pdfDoc.numPages; num++) {
      const page = await pdfDoc.getPage(num);
      const baseViewport = page.getViewport({ scale: 1 });
      const fitScale = containerW / baseViewport.width;
      const effectiveScale = Math.min(2.6, Math.max(0.6, fitScale * scale));
      const dpr = Math.min(window.devicePixelRatio || 1, 2);

      const viewport = page.getViewport({ scale: effectiveScale * dpr });
      const canvas = document.createElement('canvas');
      canvas.width = viewport.width;
      canvas.height = viewport.height;
      canvas.style.width = Math.floor(viewport.width / dpr) + 'px';
      canvas.style.height = Math.floor(viewport.height / dpr) + 'px';

      stage.appendChild(canvas);
      await page.render({ canvasContext: canvas.getContext('2d'), viewport }).promise;
    }
    rendering = false;
  }

  pdfjsLib.getDocument(pdfURL).promise.then(doc => {
    pdfDoc = doc;
    if (pageInfo) pageInfo.textContent = doc.numPages + (doc.numPages === 1 ? ' page' : ' pages');
    renderAllPages();
  }).catch(err => {
    stage.innerHTML = '<div style="color:#fff;padding:24px;text-align:center;">Unable to preview PDF inline. <a href="' + pdfURL + '" target="_blank" style="color:#fde68a;text-decoration:underline;">Open PDF in new tab</a></div>';
    console.error('PDF.js error:', err);
  });

  if (zoomInBtn) zoomInBtn.addEventListener('click', () => { scale = Math.min(2.0, scale + 0.2); renderAllPages(); });
  if (zoomOutBtn) zoomOutBtn.addEventListener('click', () => { scale = Math.max(0.6, scale - 0.2); renderAllPages(); });
  if (zoomFitBtn) zoomFitBtn.addEventListener('click', () => { scale = 1.0; renderAllPages(); });

  // Auto-refit PDF canvas smoothly whenever viewport width or device orientation changes
  let lastStageW = stage.clientWidth;
  let resizeTimer = null;
  function handleAutoFit() {
    const curW = stage.clientWidth;
    if (!pdfDoc || Math.abs(curW - lastStageW) < 24) return;
    lastStageW = curW;
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => { renderAllPages(); }, 180);
  }
  if (typeof ResizeObserver !== 'undefined') {
    new ResizeObserver(handleAutoFit).observe(stage);
  } else {
    window.addEventListener('resize', handleAutoFit);
  }
}

// =========================================================================
// Copy Registration Invite Link Helper
// =========================================================================
function copyInviteLink(btn, url) {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(url).then(() => {
      const old = btn.textContent;
      btn.textContent = 'Copied!';
      setTimeout(() => { btn.textContent = old; }, 1800);
    }).catch(() => fallbackCopy(btn, url));
  } else {
    fallbackCopy(btn, url);
  }
}

function fallbackCopy(btn, text) {
  const ta = document.createElement('textarea');
  ta.value = text;
  document.body.appendChild(ta);
  ta.select();
  document.execCommand('copy');
  ta.remove();
  const old = btn.textContent;
  btn.textContent = 'Copied!';
  setTimeout(() => { btn.textContent = old; }, 1800);
}

// =========================================================================
// Direct Vector PDF Printing (Approved SOPs Only — Desktop, Tablet & Mobile)
// =========================================================================
function printSOPPDF(pdfURL) {
  const isMobile = /Android|iPhone|iPad|iPod/i.test(navigator.userAgent);
  if (isMobile) {
    window.open(pdfURL, '_blank', 'noopener');
    return;
  }

  let frame = document.getElementById('nkb-pdf-print-frame');
  if (frame) frame.remove();

  frame = document.createElement('iframe');
  frame.id = 'nkb-pdf-print-frame';
  frame.style.position = 'fixed';
  frame.style.right = '0';
  frame.style.bottom = '0';
  frame.style.width = '1px';
  frame.style.height = '1px';
  frame.style.border = '0';
  frame.style.opacity = '0';
  frame.src = pdfURL;

  frame.onload = () => {
    setTimeout(() => {
      try {
        frame.contentWindow.focus();
        frame.contentWindow.print();
      } catch (err) {
        window.open(pdfURL, '_blank', 'noopener');
      }
    }, 350);
  };

  document.body.appendChild(frame);
}

// =========================================================================
// Registration Form Live Preview & Password Match Helper
// =========================================================================
function initRegisterHelpers() {
  const pw = document.getElementById('password');
  const cpw = document.getElementById('confirm_password');
  const toggle = document.getElementById('toggle-reg-password');
  const status = document.getElementById('password-match-status');

  if (toggle && pw && cpw) {
    toggle.addEventListener('change', () => {
      const t = toggle.checked ? 'text' : 'password';
      pw.type = t;
      cpw.type = t;
    });
  }

  function updateMatch() {
    if (!pw || !cpw || !status) return;
    if (!cpw.value) {
      status.textContent = '';
      return;
    }
    if (pw.value === cpw.value) {
      status.textContent = '✓ Passwords match';
      status.style.color = 'var(--success)';
    } else {
      status.textContent = '✗ Passwords do not match';
      status.style.color = 'var(--danger)';
    }
  }
  if (pw && cpw) {
    pw.addEventListener('input', updateMatch);
    cpw.addEventListener('input', updateMatch);
  }

  const empIn = document.getElementById('employee_no');
  const nameIn = document.getElementById('full_name');
  const posIn = document.getElementById('position');
  const prevEmp = document.getElementById('live-prev-emp');
  const prevName = document.getElementById('live-prev-name');
  const prevPos = document.getElementById('live-prev-pos');

  if (empIn && prevEmp) {
    empIn.addEventListener('input', () => { prevEmp.textContent = empIn.value.trim() || 'Employee No.'; });
  }
  if (nameIn && prevName) {
    nameIn.addEventListener('input', () => { prevName.textContent = nameIn.value.trim() || 'Your Full Name'; });
  }
  if (posIn && prevPos) {
    posIn.addEventListener('input', () => { prevPos.textContent = posIn.value.trim() || 'Your Position'; });
  }
}

// =========================================================================
// Designer Theme Studio (Instant Live Switch + Account Persistence)
// =========================================================================
function syncThemeCards(activeTheme) {
  document.querySelectorAll('[data-theme-option]').forEach(btn => {
    btn.classList.toggle('active', btn.getAttribute('data-theme-option') === activeTheme);
  });
}

function openThemeStudio() {
  const modal = document.getElementById('theme-studio-modal');
  if (!modal) return;
  const current = document.documentElement.getAttribute('data-theme') || 'executive-gold';
  syncThemeCards(current);
  modal.classList.add('open');
}

function closeThemeStudio() {
  const modal = document.getElementById('theme-studio-modal');
  if (modal) modal.classList.remove('open');
}

function selectWorkspaceTheme(themeId) {
  document.documentElement.setAttribute('data-theme', themeId);
  syncThemeCards(themeId);
  try {
    localStorage.setItem('nkb_theme', themeId);
  } catch (e) {}

  fetch('/profile/theme', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'Accept': 'application/json'
    },
    body: JSON.stringify({ theme: themeId })
  }).catch(() => {});
}

function initThemeStudio() {
  const current = document.documentElement.getAttribute('data-theme') || 'executive-gold';
  try {
    localStorage.setItem('nkb_theme', current);
  } catch (e) {}
  syncThemeCards(current);
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closeThemeStudio();
  });
}

document.addEventListener('DOMContentLoaded', () => {
  initThemeStudio();
  initSignaturePad();
  initChecklists();
  initDropzones();
  initPDFViewer();
  initRegisterHelpers();
});
