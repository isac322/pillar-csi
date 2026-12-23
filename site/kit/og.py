"""Renders ../public/og.png, the 1200x630 link preview, from the built landing page.

It reuses the landing's own scene and fonts, so the preview matches the page people arrive on.

npm run build
uv run --with playwright python -m playwright install chromium
uv run --with playwright python kit/og.py   (CHROMIUM=path uses a browser you already have)
"""

import functools
import http.server
import os
import pathlib
import threading

from playwright.sync_api import sync_playwright

SITE = pathlib.Path(__file__).resolve().parent.parent

STYLE = """
html, body { margin: 0; width: 1200px; height: 630px; overflow: hidden; }
body.og { position: relative; background: radial-gradient(760px 520px at 74% 48%, #2a5c4a, #15352b 78%); color: #f1ead6; --fg: #f1ead6; --fg-2: #b9c7be; }
.og .logo { position: absolute; left: 64px; top: 56px; height: 52px; width: auto; }
.og h1 { position: absolute; left: 64px; top: 168px; margin: 0; width: 520px; font: 720 65px/1.06 var(--display); letter-spacing: -0.022em; color: #f8f3e4; }
.og p { position: absolute; left: 64px; bottom: 58px; margin: 0; font: 520 25px/1.4 var(--sans); color: #c9d5cc; }
.og .assembly { position: absolute; left: 536px; top: 66px; width: 648px; }
.og .callout, .og .scene .tx-soft { display: none; }
.og .scene .tx-plate, .og .scene .tx { font-size: 17px; }
.og .scene .tx-thin { font-size: 15px; }
.og .scene .tx-pod { font-size: 24px; }
*, *::before, *::after { animation: none !important; transition: none !important; }
"""

COMPOSE = """() => {
  const scene = document.querySelector('[data-assembly="mix"]');
  const logo = Object.assign(new Image(), { src: '/brand/logo.svg', className: 'logo' });
  const h1 = Object.assign(document.createElement('h1'), { textContent: 'Export your ZFS and LVM pools to Kubernetes.' });
  const p = document.createElement('p');
  p.innerHTML = 'NVMe-oF/TCP, iSCSI and NFSv4.2<br>One Helm release';
  document.body.className = 'og';
  document.body.replaceChildren(logo, h1, p, scene);
  return Promise.all([document.fonts.ready, logo.decode()]);
}"""


class Quiet(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *args):
        pass


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(Quiet, directory=str(SITE / "dist")))
threading.Thread(target=server.serve_forever, daemon=True).start()
with sync_playwright() as p:
    browser = p.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
    page = browser.new_page(viewport={"width": 1200, "height": 630}, reduced_motion="reduce")
    page.goto(f"http://127.0.0.1:{server.server_port}/", wait_until="load")
    page.add_style_tag(content=STYLE)
    page.evaluate(COMPOSE)
    page.wait_for_timeout(500)
    page.screenshot(path=str(SITE / "public/og.png"))
    browser.close()
