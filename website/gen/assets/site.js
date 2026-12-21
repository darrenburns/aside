(function () {
  'use strict';

  var root = document.documentElement;
  var body = document.body;
  var rootPrefix = body.getAttribute('data-root-prefix') || '.';
  var defaultTheme = body.getAttribute('data-default-theme') || 'lantern';

  // --- Toast helper ---
  var toastEl = document.getElementById('site-toast');
  var toastTimer = null;
  function showToast(msg) {
    if (!toastEl) return;
    toastEl.textContent = msg;
    toastEl.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () {
      toastEl.classList.remove('show');
    }, 1800);
  }

  // --- Theme switcher (synced across navbar dots, popover, landing cards, config table) ---
  var activeThemeLabel = document.getElementById('active-theme-label');
  var themePopover = document.getElementById('theme-popover');
  var themeMenuToggle = document.getElementById('theme-menu-toggle');

  function syncThemeUI(themeName) {
    if (activeThemeLabel) activeThemeLabel.textContent = themeName;
    document.querySelectorAll('[data-set-theme]').forEach(function (el) {
      var isMatch = el.getAttribute('data-set-theme') === themeName;
      el.classList.toggle('active', isMatch);
      if (el.classList.contains('theme-dot') || el.classList.contains('theme-card')) {
        el.setAttribute('aria-pressed', isMatch ? 'true' : 'false');
      }
    });
  }

  function applyTheme(themeName, announce) {
    if (!themeName) return;
    root.setAttribute('data-theme', themeName);
    try {
      localStorage.setItem('aside-docs-theme', themeName);
    } catch (e) {}
    syncThemeUI(themeName);
    if (announce) showToast('Theme → ' + themeName);
  }

  syncThemeUI(root.getAttribute('data-theme') || defaultTheme);

  document.addEventListener('click', function (e) {
    var themeBtn = e.target.closest('[data-set-theme]');
    if (themeBtn) {
      applyTheme(themeBtn.getAttribute('data-set-theme'), true);
      if (themePopover && !themePopover.hidden) {
        themePopover.hidden = true;
        if (themeMenuToggle) themeMenuToggle.setAttribute('aria-expanded', 'false');
      }
      return;
    }

    if (themePopover && !themePopover.hidden) {
      var control = document.getElementById('theme-control');
      if (control && !control.contains(e.target)) {
        themePopover.hidden = true;
        if (themeMenuToggle) themeMenuToggle.setAttribute('aria-expanded', 'false');
      }
    }
  });

  if (themeMenuToggle && themePopover) {
    themeMenuToggle.addEventListener('click', function (e) {
      e.stopPropagation();
      var nextOpen = themePopover.hidden;
      themePopover.hidden = !nextOpen;
      themeMenuToggle.setAttribute('aria-expanded', nextOpen ? 'true' : 'false');
    });
  }

  // --- Clipboard copy buttons (code panels & hero install pill) ---
  function copyText(text, onDone) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(onDone, onDone);
    } else {
      onDone();
    }
  }

  document.addEventListener('click', function (e) {
    var codeBtn = e.target.closest('[data-copy-code]');
    if (codeBtn) {
      var panel = codeBtn.closest('.code-panel');
      var codeEl = panel && panel.querySelector('pre code');
      if (!codeEl) return;
      var txt = codeEl.textContent || '';
      copyText(txt, function () {
        var prev = codeBtn.textContent;
        codeBtn.textContent = 'Copied ✓';
        showToast('Copied to clipboard');
        setTimeout(function () {
          codeBtn.textContent = prev;
        }, 1400);
      });
      return;
    }

    var pill = e.target.closest('[data-copy-text]');
    if (pill) {
      var text = pill.getAttribute('data-copy-text') || '';
      var tag = pill.querySelector('.cmd-copy-tag');
      copyText(text, function () {
        showToast('Copied install command');
        if (tag) {
          var prev = tag.textContent;
          tag.textContent = 'Copied ✓';
          setTimeout(function () {
            tag.textContent = prev;
          }, 1400);
        }
      });
    }
  });

  // --- Mobile Sidebar Drawer ---
  var sidebar = document.getElementById('docs-sidebar');
  var drawerBackdrop = document.getElementById('drawer-backdrop');
  var menuOpenBtn = document.getElementById('mobile-menu-open');
  var menuCloseBtn = document.getElementById('mobile-menu-close');

  function setDrawerOpen(open) {
    if (!sidebar) return;
    sidebar.classList.toggle('open', open);
    if (drawerBackdrop) drawerBackdrop.hidden = !open;
    if (menuOpenBtn) menuOpenBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
  }
  if (menuOpenBtn) menuOpenBtn.addEventListener('click', function () { setDrawerOpen(true); });
  if (menuCloseBtn) menuCloseBtn.addEventListener('click', function () { setDrawerOpen(false); });
  if (drawerBackdrop) drawerBackdrop.addEventListener('click', function () { setDrawerOpen(false); });

  // --- Screenshot Lightbox ---
  var lightboxModal = document.getElementById('lightbox-modal');
  var lightboxImg = document.getElementById('lightbox-img');
  var lightboxCaption = document.getElementById('lightbox-caption');
  var lightboxClose = document.getElementById('lightbox-close');

  function openLightbox(src, alt) {
    if (!lightboxModal || !lightboxImg) return;
    lightboxImg.src = src;
    lightboxImg.alt = alt || '';
    if (lightboxCaption) lightboxCaption.textContent = alt || '';
    lightboxModal.hidden = false;
  }
  function closeLightbox() {
    if (lightboxModal) lightboxModal.hidden = true;
  }
  document.addEventListener('click', function (e) {
    var trigger = e.target.closest('[data-lightbox-src]');
    if (trigger) {
      openLightbox(trigger.getAttribute('data-lightbox-src'), trigger.getAttribute('data-lightbox-alt'));
    }
  });
  if (lightboxClose) lightboxClose.addEventListener('click', closeLightbox);
  if (lightboxModal) {
    lightboxModal.addEventListener('click', function (e) {
      if (e.target === lightboxModal) closeLightbox();
    });
  }

  // --- Scrollspy for Right "On This Page" TOC ---
  var tocLinks = Array.prototype.slice.call(document.querySelectorAll('#toc-list .toc-link'));
  if (tocLinks.length > 0) {
    var headings = tocLinks
      .map(function (link) {
        var id = link.getAttribute('data-toc-id');
        return { id: id, link: link, el: document.getElementById(id) };
      })
      .filter(function (item) { return !!item.el; });

    function updateActiveTOC() {
      if (headings.length === 0) return;
      var scrollPos = window.scrollY + 110;
      var current = headings[0];
      for (var i = 0; i < headings.length; i++) {
        if (headings[i].el.offsetTop <= scrollPos) {
          current = headings[i];
        } else {
          break;
        }
      }
      tocLinks.forEach(function (l) { l.classList.remove('active'); });
      if (current) current.link.classList.add('active');
    }

    var ticking = false;
    window.addEventListener('scroll', function () {
      if (!ticking) {
        ticking = true;
        window.requestAnimationFrame(function () {
          updateActiveTOC();
          ticking = false;
        });
      }
    }, { passive: true });
    updateActiveTOC();
  }

  // --- Client-Side Instant Search (Cmd+K / Ctrl+K / '/') ---
  var searchModal = document.getElementById('search-modal');
  var searchInput = document.getElementById('search-input');
  var searchResults = document.getElementById('search-results');
  var searchOpenBtn = document.getElementById('search-open');
  var searchIndex = null;
  var selectedIdx = 0;
  var currentMatches = [];

  function rootBase() {
    if (rootPrefix === '.') return '';
    return rootPrefix.replace(/\/+$/, '') + '/';
  }

  function pageHref(slug, anchor) {
    var prefix = rootBase();
    var base = slug === 'index'
      ? (prefix || './')
      : prefix + slug + '/';
    return anchor ? base + '#' + anchor : base;
  }

  function escapeHTML(str) {
    return str
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function highlightMatches(text, terms) {
    var safe = escapeHTML(text);
    terms.forEach(function (term) {
      if (!term) return;
      var escaped = term.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
      safe = safe.replace(new RegExp('(' + escaped + ')', 'gi'), '<mark>$1</mark>');
    });
    return safe;
  }

  function loadSearchIndex() {
    if (searchIndex) return Promise.resolve(searchIndex);
    var url = rootBase() + 'search-index.json';
    return fetch(url)
      .then(function (r) { return r.json(); })
      .then(function (data) {
        searchIndex = data || [];
        return searchIndex;
      })
      .catch(function () {
        searchIndex = [];
        return searchIndex;
      });
  }

  function runSearch(query) {
    if (!searchResults) return;
    if (!searchIndex) {
      searchResults.innerHTML = '<div class="search-empty">Loading index…</div>';
      return;
    }

    var q = (query || '').trim().toLowerCase();
    var terms = q ? q.split(/\s+/).filter(Boolean) : [];
    var scored = [];

    if (terms.length === 0) {
      // Show top-level pages as quick jumps when input is empty.
      searchIndex.forEach(function (doc) {
        scored.push({
          score: 1,
          title: doc.title,
          section: doc.section,
          snippet: doc.description,
          href: pageHref(doc.slug, '')
        });
      });
    } else {
      searchIndex.forEach(function (doc) {
        var titleLower = (doc.title || '').toLowerCase();
        var descLower = (doc.description || '').toLowerCase();

        // Check page-level match and best section match.
        var best = null;
        var pageScore = 0;
        var allMatchPage = true;
        terms.forEach(function (t) {
          var hit = false;
          if (titleLower.indexOf(t) !== -1) { pageScore += 12; hit = true; }
          if (descLower.indexOf(t) !== -1) { pageScore += 5; hit = true; }
          if (!hit) allMatchPage = false;
        });
        if (allMatchPage && pageScore > 0) {
          best = {
            score: pageScore + 4,
            title: doc.title,
            section: doc.section,
            snippet: doc.description,
            href: pageHref(doc.slug, '')
          };
        }

        (doc.sections || []).forEach(function (sec) {
          var hLower = (sec.Heading || '').toLowerCase();
          var tLower = (sec.Text || '').toLowerCase();
          var combined = titleLower + ' ' + hLower + ' ' + tLower;
          var sScore = 0;
          for (var i = 0; i < terms.length; i++) {
            var term = terms[i];
            if (combined.indexOf(term) === -1) return;
            if (hLower.indexOf(term) !== -1) sScore += 9;
            if (titleLower.indexOf(term) !== -1) sScore += 5;
            if (tLower.indexOf(term) !== -1) sScore += 3;
          }
          var displayTitle = sec.Heading && sec.Heading !== doc.title
            ? doc.title + ' · ' + sec.Heading
            : doc.title;
          var snippet = sec.Text || doc.description || '';
          if (snippet.length > 155) snippet = snippet.slice(0, 155) + '…';
          if (!best || sScore > best.score) {
            best = {
              score: sScore,
              title: displayTitle,
              section: doc.section,
              snippet: snippet,
              href: pageHref(doc.slug, sec.Anchor || '')
            };
          }
        });

        if (best) scored.push(best);
      });
      scored.sort(function (a, b) { return b.score - a.score; });
    }

    currentMatches = scored.slice(0, 12);
    selectedIdx = 0;
    renderSearchResults(terms);
  }

  function renderSearchResults(terms) {
    if (!searchResults) return;
    if (currentMatches.length === 0) {
      searchResults.innerHTML = '<div class="search-empty">No matching documentation pages.</div>';
      return;
    }
    searchResults.innerHTML = currentMatches.map(function (m, i) {
      var cls = 'search-result-item' + (i === selectedIdx ? ' selected' : '');
      return '<a class="' + cls + '" role="option" href="' + escapeHTML(m.href) + '">' +
        '<div class="search-result-top">' +
          '<span class="search-result-title">' + highlightMatches(m.title, terms) + '</span>' +
          '<span class="search-result-section">' + escapeHTML(m.section) + '</span>' +
        '</div>' +
        '<div class="search-result-snippet">' + highlightMatches(m.snippet, terms) + '</div>' +
      '</a>';
    }).join('');
  }

  function openSearch() {
    if (!searchModal || !searchInput) return;
    searchModal.hidden = false;
    searchInput.value = '';
    searchInput.focus();
    loadSearchIndex().then(function () {
      runSearch('');
    });
  }

  function closeSearch() {
    if (searchModal) searchModal.hidden = true;
  }

  if (searchOpenBtn) searchOpenBtn.addEventListener('click', openSearch);
  if (searchModal) {
    searchModal.addEventListener('click', function (e) {
      if (e.target === searchModal) closeSearch();
    });
  }
  if (searchInput) {
    searchInput.addEventListener('input', function () {
      runSearch(searchInput.value);
    });
    searchInput.addEventListener('keydown', function (e) {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        if (currentMatches.length > 0) {
          selectedIdx = (selectedIdx + 1) % currentMatches.length;
          updateSelectedResult();
        }
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        if (currentMatches.length > 0) {
          selectedIdx = (selectedIdx - 1 + currentMatches.length) % currentMatches.length;
          updateSelectedResult();
        }
      } else if (e.key === 'Enter' && currentMatches[selectedIdx]) {
        e.preventDefault();
        window.location.href = currentMatches[selectedIdx].href;
      }
    });
  }

  function updateSelectedResult() {
    if (!searchResults) return;
    var items = searchResults.querySelectorAll('.search-result-item');
    items.forEach(function (el, i) {
      el.classList.toggle('selected', i === selectedIdx);
      if (i === selectedIdx) el.scrollIntoView({ block: 'nearest' });
    });
  }

  // Global keyboard shortcuts: Cmd/Ctrl+K, '/', and Esc
  document.addEventListener('keydown', function (e) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      if (searchModal && !searchModal.hidden) closeSearch();
      else openSearch();
      return;
    }

    var tag = e.target && e.target.tagName ? e.target.tagName.toLowerCase() : '';
    var inEditable = tag === 'input' || tag === 'textarea' || (e.target && e.target.isContentEditable);
    if (!inEditable && !e.metaKey && !e.ctrlKey && !e.altKey && e.key === '/') {
      e.preventDefault();
      openSearch();
      return;
    }

    if (e.key === 'Escape') {
      if (searchModal && !searchModal.hidden) closeSearch();
      if (lightboxModal && !lightboxModal.hidden) closeLightbox();
      if (themePopover && !themePopover.hidden) {
        themePopover.hidden = true;
        if (themeMenuToggle) themeMenuToggle.setAttribute('aria-expanded', 'false');
      }
      if (sidebar && sidebar.classList.contains('open')) setDrawerOpen(false);
    }
  });

  // =========================================================================
  // Real Terminal Hero Video — Synced 5-Chapter Scrubber & Playback Controls
  // =========================================================================
  (function initHeroVideo() {
    var video = document.getElementById('hero-video');
    var stage = document.getElementById('hero-demo');
    if (!video || !stage) return;

    var reducedMotion = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    var toggleBtn = document.getElementById('demo-toggle-play');
    var replayBtn = document.getElementById('demo-replay');
    var chapters = Array.prototype.slice.call(stage.querySelectorAll('[data-chapter-start]')).map(function (btn) {
      return {
        btn: btn,
        bar: btn.querySelector('.step-progress'),
        start: parseFloat(btn.getAttribute('data-chapter-start')) || 0,
        end: parseFloat(btn.getAttribute('data-chapter-end')) || 20.16
      };
    });

    function syncPlayButton() {
      if (!toggleBtn) return;
      var paused = video.paused;
      toggleBtn.textContent = paused ? 'Play' : 'Pause';
      toggleBtn.setAttribute('aria-label', paused ? 'Play video' : 'Pause video');
    }

    function updateChapters() {
      var t = video.currentTime || 0;
      var dur = (video.duration && isFinite(video.duration)) ? video.duration : 20.16;
      for (var i = 0; i < chapters.length; i++) {
        var ch = chapters[i];
        var chEnd = (i === chapters.length - 1) ? Math.max(dur, ch.end) : ch.end;
        var active = t >= ch.start && (t < chEnd || i === chapters.length - 1);
        ch.btn.classList.toggle('active', active);
        ch.btn.setAttribute('aria-selected', active ? 'true' : 'false');
        if (ch.bar) {
          var scale = 0;
          if (t >= chEnd) scale = 1;
          else if (active && chEnd > ch.start) scale = Math.max(0, Math.min(1, (t - ch.start) / (chEnd - ch.start)));
          ch.bar.style.transform = 'scaleX(' + scale.toFixed(3) + ')';
        }
      }
    }

    if (reducedMotion) {
      video.removeAttribute('autoplay');
      video.pause();
    }

    chapters.forEach(function (ch) {
      ch.btn.addEventListener('click', function () {
        video.currentTime = ch.start + 0.02;
        video.play().catch(function () {});
        updateChapters();
      });
    });

    function togglePlay() {
      if (video.paused) {
        video.play().catch(function () {});
      } else {
        video.pause();
      }
    }

    video.addEventListener('click', togglePlay);
    if (toggleBtn) toggleBtn.addEventListener('click', togglePlay);
    if (replayBtn) {
      replayBtn.addEventListener('click', function () {
        video.currentTime = 0;
        video.play().catch(function () {});
      });
    }

    video.addEventListener('play', syncPlayButton);
    video.addEventListener('pause', syncPlayButton);
    video.addEventListener('timeupdate', updateChapters);
    video.addEventListener('loadedmetadata', updateChapters);

    // Smooth 60fps progress underline while playing
    function rafLoop() {
      if (!video.paused) updateChapters();
      window.requestAnimationFrame(rafLoop);
    }
    syncPlayButton();
    updateChapters();
    window.requestAnimationFrame(rafLoop);
  })();

  // =========================================================================
  // Interactive Annotated Screenshot Hotspots (Hover, Focus, Click & Chip Sync)
  // =========================================================================
  (function initAnnotatedShots() {
    var figures = Array.prototype.slice.call(document.querySelectorAll('[data-annotated-shot]'));
    figures.forEach(function (fig) {
      var stage = fig.querySelector('.annotated-shot-stage');
      var popover = fig.querySelector('.shot-popover');
      var popNum = popover && popover.querySelector('.shot-popover-num');
      var popTitle = popover && popover.querySelector('.shot-popover-title');
      var popBody = popover && popover.querySelector('.shot-popover-body');
      var detail = fig.querySelector('.annotated-shot-detail');
      var pins = Array.prototype.slice.call(fig.querySelectorAll('.shot-pin'));
      var chips = Array.prototype.slice.call(fig.querySelectorAll('.shot-chip'));
      if (!stage || !popover || pins.length === 0) return;

      var lockedId = null;
      var activeId = null;
      var activeAnchorPin = null;
      var closeTimer = null;

      function cancelClose() {
        if (closeTimer) {
          clearTimeout(closeTimer);
          closeTimer = null;
        }
      }

      function primaryPinFor(id) {
        for (var i = 0; i < pins.length; i++) {
          if (pins[i].getAttribute('data-pin-id') === id && !pins[i].classList.contains('shot-pin--pair')) {
            return pins[i];
          }
        }
        return pins[0];
      }

      function positionPopover(anchorPin) {
        if (!anchorPin || popover.hidden) return;
        var stageW = stage.clientWidth;
        var stageH = stage.clientHeight;
        var pinX = anchorPin.offsetLeft;
        var pinY = anchorPin.offsetTop;
        var popW = popover.offsetWidth || 296;
        var popH = popover.offsetHeight || 100;
        var side = anchorPin.getAttribute('data-side') || 'left';
        var gap = 20;
        var pad = 12;

        var left;
        var top;
        if (side === 'right') {
          left = pinX + gap;
          top = pinY - popH / 2;
        } else if (side === 'top-left') {
          left = pinX - popW + 16;
          top = pinY - popH - gap;
        } else {
          left = pinX - popW - gap;
          top = pinY - popH / 2;
        }

        // Keep popover cleanly inside the screenshot frame at every viewport width.
        if (left + popW > stageW - pad) left = stageW - popW - pad;
        if (left < pad) left = pad;
        if (top + popH > stageH - pad) top = stageH - popH - pad;
        if (top < pad) top = pad;

        popover.style.left = Math.round(left) + 'px';
        popover.style.top = Math.round(top) + 'px';
      }

      function show(id, anchorPin) {
        cancelClose();
        var pin = anchorPin || primaryPinFor(id);
        if (!pin) return;
        activeId = id;
        activeAnchorPin = pin;

        var title = pin.getAttribute('data-title') || '';
        var bodyHTML = pin.getAttribute('data-body-html') || '';

        fig.classList.add('has-active');
        pins.forEach(function (p) {
          var match = p.getAttribute('data-pin-id') === id;
          p.classList.toggle('is-active', match);
          p.setAttribute('aria-expanded', match ? 'true' : 'false');
        });
        chips.forEach(function (c) {
          var match = c.getAttribute('data-pin-id') === id;
          c.classList.toggle('is-active', match);
          c.setAttribute('aria-pressed', match ? 'true' : 'false');
        });

        if (popNum) popNum.textContent = id;
        if (popTitle) popTitle.textContent = title;
        if (popBody) popBody.innerHTML = bodyHTML;
        popover.hidden = false;
        positionPopover(pin);

        // Mobile detail bar mirror (shown automatically on narrow touch viewports).
        if (detail) {
          if (window.innerWidth <= 640) {
            detail.innerHTML = '<strong>' + id + '. ' + escapeHTML(title) + '</strong>' + bodyHTML;
            detail.hidden = false;
          } else {
            detail.hidden = true;
          }
        }
      }

      function hide(force) {
        cancelClose();
        if (!force && lockedId) {
          show(lockedId, primaryPinFor(lockedId));
          return;
        }
        lockedId = null;
        activeId = null;
        activeAnchorPin = null;
        fig.classList.remove('has-active');
        pins.forEach(function (p) {
          p.classList.remove('is-active');
          p.setAttribute('aria-expanded', 'false');
        });
        chips.forEach(function (c) {
          c.classList.remove('is-active');
          c.setAttribute('aria-pressed', 'false');
        });
        popover.hidden = true;
        if (detail) detail.hidden = true;
      }

      function scheduleHide() {
        cancelClose();
        closeTimer = setTimeout(function () {
          hide(false);
        }, 120);
      }

      pins.forEach(function (pin) {
        var id = pin.getAttribute('data-pin-id');
        pin.addEventListener('mouseenter', function () {
          show(id, pin);
        });
        pin.addEventListener('mouseleave', scheduleHide);
        pin.addEventListener('focus', function () {
          show(id, pin);
        });
        pin.addEventListener('blur', function () {
          if (!lockedId) scheduleHide();
        });
        pin.addEventListener('click', function (e) {
          e.stopPropagation();
          if (lockedId === id) {
            hide(true);
          } else {
            lockedId = id;
            show(id, pin);
          }
        });
      });

      chips.forEach(function (chip) {
        var id = chip.getAttribute('data-pin-id');
        chip.addEventListener('mouseenter', function () {
          show(id, primaryPinFor(id));
        });
        chip.addEventListener('mouseleave', scheduleHide);
        chip.addEventListener('focus', function () {
          show(id, primaryPinFor(id));
        });
        chip.addEventListener('blur', function () {
          if (!lockedId) scheduleHide();
        });
        chip.addEventListener('click', function (e) {
          e.stopPropagation();
          if (lockedId === id) {
            hide(true);
          } else {
            lockedId = id;
            show(id, primaryPinFor(id));
          }
        });
      });

      popover.addEventListener('mouseenter', cancelClose);
      popover.addEventListener('mouseleave', scheduleHide);

      document.addEventListener('click', function (e) {
        if (lockedId && !fig.contains(e.target)) {
          hide(true);
        }
      });
      stage.addEventListener('click', function (e) {
        if (lockedId && !e.target.closest('.shot-pin') && !e.target.closest('.shot-popover')) {
          hide(true);
        }
      });
      document.addEventListener('keydown', function (e) {
        if (e.key === 'Escape' && (lockedId || activeId)) {
          hide(true);
        }
      });
      window.addEventListener('resize', function () {
        if (activeId && activeAnchorPin) {
          positionPopover(activeAnchorPin);
        }
      }, { passive: true });
    });
  })();
})();
