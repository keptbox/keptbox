# The faces helper (ADR 0039): reads a picture's path a line at a time, answers its faces. Started and fed by
# the KeptBox server; OpenCV's YuNet finds the faces, and SFace (128 numbers) or, chosen by the server's
# administrator, InsightFace's ArcFace (512 numbers, K1716) turns each into numbers.
# Usage: python3 faces.py <yunet.onnx> <sface.onnx | arcface.onnx>
import json
import sys

import cv2
import numpy

# Where ArcFace wants the eyes, the nose and the mouth's corners in its 112 by 112 picture (InsightFace's own).
ARCFACE_POINTS = numpy.array([[38.2946, 51.6963], [73.5318, 51.5014], [56.0252, 71.7366], [41.5493, 92.3655], [70.7299, 92.2041]], numpy.float32)

arcface = "arcface" in sys.argv[2].lower()

try:
    detector = cv2.FaceDetectorYN.create(sys.argv[1], "", (320, 320), 0.8, 0.3, 5000)
    if arcface:
        network = cv2.dnn.readNetFromONNX(sys.argv[2])
    else:
        recognizer = cv2.FaceRecognizerSF.create(sys.argv[2], "")
    # Tried once before saying ready: a model this OpenCV cannot run fails here, not on every photo,
    # each then taken for a photo without faces (K1715: YuNet 2023 on OpenCV 4.6).
    blank = numpy.zeros((96, 128, 3), numpy.uint8)
    detector.setInputSize((128, 96))
    detector.detect(blank)
    if arcface:
        network.setInput(cv2.dnn.blobFromImage(numpy.zeros((112, 112, 3), numpy.uint8), 1 / 127.5, (112, 112), (127.5, 127.5, 127.5), swapRB=True))
        network.forward()
except Exception as e:
    print(json.dumps({"error": "OpenCV %s cannot run the models: %s" % (cv2.__version__, str(e).strip().splitlines()[-1][:300])}), flush=True)
    sys.exit(1)
print(json.dumps({"ready": cv2.__version__}), flush=True)


def numbers(image, face):
    if not arcface:
        return recognizer.feature(recognizer.alignCrop(image, face)).flatten().tolist()
    points = face[4:14].reshape(5, 2).astype(numpy.float32)
    turn, _ = cv2.estimateAffinePartial2D(points, ARCFACE_POINTS, method=cv2.LMEDS)
    crop = cv2.warpAffine(image, turn, (112, 112), borderValue=0.0)
    network.setInput(cv2.dnn.blobFromImage(crop, 1 / 127.5, (112, 112), (127.5, 127.5, 127.5), swapRB=True))
    return network.forward().flatten().tolist()


for line in sys.stdin:
    try:
        image = cv2.imread(json.loads(line)["path"], cv2.IMREAD_COLOR)
        if image is None:
            raise ValueError("the picture cannot be read")
        height, width = image.shape[:2]
        detector.setInputSize((width, height))
        _, found = detector.detect(image)
        faces = []
        for face in found if found is not None else []:
            x, y, w, h = (float(v) for v in face[:4])
            # Smaller than this in the 2048 preview, a face is not known reliably: in a crowd photo they all
            # look alike to the model (measured: different people as close as the same person).
            if w < 80 or h < 80:
                continue
            faces.append({"box": [x / width, y / height, w / width, h / height], "score": float(face[14]), "embedding": numbers(image, face)})
        print(json.dumps({"faces": faces}), flush=True)
    except Exception as e:  # one picture's trouble is not the helper's end
        print(json.dumps({"error": str(e)}), flush=True)
