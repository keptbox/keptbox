# Draws a PDF's first page as a JPEG, at most 2048 pixels on its longer side (K1717, when pdftoppm is not
# there). Usage: python3 pdfpage.py <file.pdf> <out.jpg>
import sys

import cv2
import numpy
import pypdfium2

pdf = pypdfium2.PdfDocument(sys.argv[1])
page = pdf[0]
width, height = page.get_size()
scale = min(2048 / max(width, height, 1), 8)
image = page.render(scale=scale, rev_byteorder=False).to_numpy()
if image.ndim == 3 and image.shape[2] == 4:
    image = cv2.cvtColor(image, cv2.COLOR_BGRA2BGR)
if not cv2.imwrite(sys.argv[2], image, [cv2.IMWRITE_JPEG_QUALITY, 85]):
    sys.exit("the page could not be written")
