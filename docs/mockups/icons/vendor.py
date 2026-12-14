"""Regenerate the Hugeicons sprite in index.html from an unpacked @hugeicons/core-free-icons.

    curl -sL https://registry.npmjs.org/@hugeicons/core-free-icons/-/core-free-icons-4.4.0.tgz | tar xz -C "$dir"
    python3 -I docs/mockups/icons/vendor.py "$dir/package"
"""

import html
import json
import pathlib
import re
import shutil
import sys

ICONS = {
    'add': 'Add01',
    'alert': 'Alert02',
    'calendar': 'Calendar03',
    'captions': 'ClosedCaption',
    'check': 'Tick02',
    'chevron': 'ArrowRight01',
    'clock': 'Clock01',
    'down': 'ArrowDown02',
    'download': 'Download01',
    'file': 'File01',
    'film': 'Film02',
    'history': 'History',
    'home': 'Home01',
    'inbox': 'Inbox',
    'info': 'InformationCircle',
    'magnet': 'Magnet',
    'menu': 'Menu01',
    'monitor': 'Computer',
    'more': 'MoreHorizontal',
    'moon': 'Moon02',
    'pause': 'Pause',
    'play': 'Play',
    'radar': 'Radar01',
    'ranking': 'Ranking',
    'refresh': 'ArrowReloadHorizontal',
    'search': 'Search01',
    'server': 'Server',
    'sliders': 'SlidersHorizontal',
    'sparkles': 'AiSparkles',
    'sun': 'Sun03',
    'trash': 'Delete02',
    'tv': 'Tv01',
    'user': 'UserRound',
    'x': 'Cancel01',
}
# The .icon class sets these, so a smaller size can use a heavier stroke.
STYLED = {'key', 'stroke', 'strokeWidth', 'strokeLinecap', 'strokeLinejoin'}
EXPECTED = {'stroke': 'currentColor', 'strokeWidth': '1.5', 'strokeLinecap': 'round', 'strokeLinejoin': 'round'}

package = pathlib.Path(sys.argv[1])
here = pathlib.Path(__file__).parent
version = json.loads((package / 'package.json').read_text())['version']


def symbol(id_, name):
    source = (package / 'dist/esm' / f'{name}Icon.js').read_text()
    nodes = []
    for tag, body in re.findall(r'\["(\w+)",\s*\{([^}]*)\}\]', source):
        attrs = dict(re.findall(r'(\w+):\s*"([^"]*)"', body))
        for k, v in attrs.items():
            if k in EXPECTED and v != EXPECTED[k]:
                sys.exit(f'{name}: {k}={v} would be lost to the .icon style')
        kept = ' '.join(f'{re.sub("([A-Z])", r"-\1", k).lower()}="{html.escape(v)}"' for k, v in attrs.items() if k not in STYLED)
        nodes.append(f'<{tag} {kept}/>')
    if not nodes:
        sys.exit(f'{name}: no shapes found')
    return f'  <symbol id="i-{id_}" viewBox="0 0 24 24">{"".join(nodes)}</symbol>'


sprite = '\n'.join(symbol(i, n) for i, n in sorted(ICONS.items()))
(here / 'hugeicons.svg').write_text(f'<svg xmlns="http://www.w3.org/2000/svg">\n<!-- @hugeicons/core-free-icons {version}, MIT -->\n{sprite}\n</svg>\n')
shutil.copyfile(package / 'LICENSE.md', here / 'LICENSE.md')

page = here.parent / 'index.html'
text = page.read_text()
start, end = '<!-- hugeicons:start -->', '<!-- hugeicons:end -->'
if text.count(start) != 1 or text.count(end) != 1:
    sys.exit('index.html needs one hugeicons:start and one hugeicons:end marker')
head, rest = text.split(start)
_, tail = rest.split(end)
page.write_text(f'{head}{start}\n<!-- @hugeicons/core-free-icons {version}, MIT, docs/mockups/icons/LICENSE.md -->\n{sprite}\n  {end}{tail}')
print(f'{len(ICONS)} icons from {version}')
