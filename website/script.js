// Vyoma website: contact details, lead form, campaign tracking.
(function () {
  // Fill these in to show direct contact options next to the form. Leave empty to hide.
  var CONTACT = {
    phone: '',     // e.g. '+919876543210'
    whatsapp: '',  // digits only with country code, e.g. '919876543210'
    email: ''      // e.g. 'hello@yourdomain.com'
  };

  document.getElementById('yr').textContent = new Date().getFullYear();

  // direct contact block
  var any = false;
  function show(id, href, text) {
    var el = document.getElementById(id);
    el.href = href; if (text) el.textContent = text; el.hidden = false; any = true;
  }
  if (CONTACT.phone) show('d-call', 'tel:' + CONTACT.phone, 'Call ' + CONTACT.phone);
  if (CONTACT.whatsapp) show('d-wa', 'https://wa.me/' + CONTACT.whatsapp + '?text=' + encodeURIComponent('Hi, I want a demo of Vyoma POS.'));
  if (CONTACT.email) show('d-mail', 'mailto:' + CONTACT.email, CONTACT.email);
  document.getElementById('direct').hidden = !any;

  // remember where the visitor came from (shows up in the CRM Reports by source)
  var q = new URLSearchParams(location.search), utm = {};
  ['utm_source', 'utm_medium', 'utm_campaign'].forEach(function (k) {
    var v = q.get(k);
    if (v) { try { sessionStorage.setItem(k, v); } catch (e) {} }
    try { utm[k] = sessionStorage.getItem(k) || ''; } catch (e) { utm[k] = v || ''; }
  });

  var form = document.getElementById('lead');
  var box = document.getElementById('formbox');
  var btn = document.getElementById('send');
  var status = document.getElementById('status');

  function setErr(name, msg) {
    var el = form.querySelector('[data-for="' + name + '"]');
    var input = form.elements[name];
    if (el) el.textContent = msg || '';
    if (input) input.setAttribute('aria-invalid', msg ? 'true' : 'false');
  }

  function validate() {
    var ok = true, first = null;
    function bad(n, m) { setErr(n, m); ok = false; if (!first) first = form.elements[n]; }
    ['contact_name', 'phone', 'business_name', 'email'].forEach(function (n) { setErr(n, ''); });
    var v = function (n) { return form.elements[n].value.trim(); };
    if (!v('contact_name')) bad('contact_name', 'Please enter your name');
    var digits = v('phone').replace(/[\s\-()]/g, '').replace(/^(\+?91|0)(?=\d{10}$)/, '');
    if (!/^[6-9]\d{9}$/.test(digits)) bad('phone', 'Enter a valid 10 digit mobile number');
    if (!v('business_name')) bad('business_name', 'Please enter your restaurant or shop name');
    if (v('email') && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v('email'))) bad('email', 'Enter a valid email or leave it empty');
    if (first) first.focus();
    return ok;
  }

  function showError(msg) {
    status.className = 'status bad';
    status.textContent = msg || 'Abhi form submit nahi ho paya, kripya humein call karein.';
  }

  form.addEventListener('submit', function (e) {
    e.preventDefault();
    status.className = 'status'; status.textContent = '';
    if (!validate()) return;

    var f = form.elements;
    var needs = Array.prototype.map.call(form.querySelectorAll('input[name="needs"]:checked'), function (c) { return c.value; });
    var payload = {
      contact_name: f.contact_name.value, phone: f.phone.value, business_name: f.business_name.value,
      city: f.city.value, email: f.email.value, business_type: f.business_type.value, outlets: f.outlets.value,
      needs: needs, message: f.message.value, company_site: f.company_site.value,
      utm_source: utm.utm_source, utm_medium: utm.utm_medium, utm_campaign: utm.utm_campaign
    };

    btn.disabled = true; btn.textContent = 'Sending...';
    fetch('/api/lead', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) })
      .then(function (r) { return r.json().catch(function () { return {}; }).then(function (d) { return { ok: r.ok, d: d }; }); })
      .then(function (res) {
        if (res.ok) { box.classList.add('sent'); box.scrollIntoView({ block: 'center', behavior: 'smooth' }); return; }
        showError(res.d.error);
      })
      // network errors read differently in every browser, so never print them
      .catch(function () { showError(); })
      .then(function () { btn.disabled = false; btn.textContent = 'Request free demo'; });
  });
})();

// scroll reveal
(function () {
  if (!('IntersectionObserver' in window) || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  var els = document.querySelectorAll('.card, .app, .tour-item, .tour .frame, .kirana .frame, .steps li, .flow li, .mod, .checks li, .quote');
  var io = new IntersectionObserver(function (es) {
    es.forEach(function (e) { if (e.isIntersecting) { e.target.classList.add('in'); io.unobserve(e.target); } });
  }, { threshold: 0.12, rootMargin: '0px 0px -40px 0px' });
  els.forEach(function (el, i) { el.classList.add('rv'); el.style.transitionDelay = (i % 3) * 70 + 'ms'; io.observe(el); });
})();
