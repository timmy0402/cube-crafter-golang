"""Makes want_<puzzle>.png, the reference output for imaging_test.go.

Each src_<puzzle>.png is an image the Scrambler returned. The steps below are
Pillow's: resize to 500x300 with the default filter (bicubic for RGBA), then
contrast x2. Run it from the repository root with Pillow installed:

    python -P app/adapter/imaging/testdata/make_want.py

The want files were made with Pillow 12.1.0. CI doesn't run this script: it
compares against the committed PNGs.
"""

import pathlib

from PIL import Image, ImageEnhance

HERE = pathlib.Path(__file__).parent

for src in sorted(HERE.glob("src_*.png")):
    with Image.open(src) as img:
        resized = img.resize((500, 300))
        enhanced = ImageEnhance.Contrast(resized).enhance(2)
        enhanced.save(HERE / src.name.replace("src_", "want_"), format="PNG")
        print(src.name, img.mode, img.size, "->", enhanced.mode, enhanced.size)
