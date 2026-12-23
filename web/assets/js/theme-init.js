/* Applies the stored light/dark choice and text size before the first paint, so the page never flashes the other theme
   or the other size.
   Text size (ADR 0025): the choice of this browser (localStorage "tv-text-size", in percent) among the levels of the page
   (<meta name="tv-text-sizes">); without one 100. A choice that is no level any more counts as the nearest level. It is
   set as the CSS variable --tv-text-scale, which the root font size and so every size in rem follows, and as the
   attribute data-text-size; from 125 on <html> also has data-text-large, with which the stylesheet lets the header
   scroll away on a small window instead of covering the page. */
(function () {
  var root = document.documentElement;

  function read(key) {
    try {
      return localStorage.getItem(key);
    } catch (e) {
      return null; // storage may be blocked; the automatic theme and 100 % are fine
    }
  }

  var theme = read('tv-theme');
  if (theme === 'light' || theme === 'dark') {
    root.setAttribute('data-theme', theme);
  }

  var meta = document.querySelector('meta[name="tv-text-sizes"]');
  var levels = ((meta && meta.getAttribute('content')) || '').split(',').map(Number).filter(function (n) { return n > 0; });
  if (!levels.length) { levels = [100]; }

  function nearest(size) {
    return levels.reduce(function (best, n) { return Math.abs(n - size) < Math.abs(best - size) ? n : best; });
  }

  function apply(size) {
    root.style.setProperty('--tv-text-scale', String(size / 100));
    root.setAttribute('data-text-size', String(size));
    if (size >= 125) { root.setAttribute('data-text-large', ''); } else { root.removeAttribute('data-text-large'); }
  }

  apply(nearest(Number(read('tv-text-size')) || 100));
  window.tvText = {
    levels: levels,
    current: function () { return Number(root.getAttribute('data-text-size')) || 100; },
    set: function (size) {
      var next = nearest(Number(size) || 100);
      apply(next);
      try { localStorage.setItem('tv-text-size', String(next)); } catch (e) { /* the choice just does not survive a reload */ }
    }
  };
})();
