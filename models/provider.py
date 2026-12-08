"""Loopback CLIP / SigLIP embedding service for weights already on this machine."""
import argparse
import base64
import io
import json
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

import torch
from PIL import Image, ImageOps
from transformers import AutoModel, AutoProcessor


def serve():
    parser = argparse.ArgumentParser()
    parser.add_argument("--model", type=Path, required=True)
    parser.add_argument("--device", choices=["cpu", "cuda", "mps"], default="cpu")
    parser.add_argument("--port", type=int, default=8790)
    args = parser.parse_args()
    processor = AutoProcessor.from_pretrained(args.model, local_files_only=True)
    model = AutoModel.from_pretrained(args.model, local_files_only=True).to(args.device).eval()

    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            if self.path != "/embed":
                self.send_error(404)
                return
            try:
                length = int(self.headers.get("Content-Length", 0))
                if not 0 < length < 58_000_000:
                    self.send_error(413)
                    return
                payload = json.loads(self.rfile.read(length))
                with torch.inference_mode():
                    if "image" in payload:
                        with Image.open(io.BytesIO(base64.b64decode(payload["image"], validate=True))) as source:
                            if source.width * source.height > 50_000_000:
                                raise ValueError("Image is too large")
                            image = ImageOps.exif_transpose(source).convert("RGB")
                        inputs = processor(images=image, return_tensors="pt").to(args.device)
                        result = model.get_image_features(**inputs)
                    else:
                        max_length = getattr(model.config.text_config, "max_position_embeddings", 77)
                        inputs = processor(text=[payload["text"]], padding="max_length", max_length=max_length,
                                           truncation=True, return_tensors="pt").to(args.device)
                        result = model.get_text_features(**inputs)
                    vector = result if torch.is_tensor(result) else result.pooler_output
                    vector = torch.nn.functional.normalize(vector, dim=-1)[0].cpu().tolist()
                data = json.dumps({"embedding": vector}).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)
            except (ValueError, KeyError, OSError, RuntimeError) as error:
                self.send_error(422, error.__class__.__name__)

    HTTPServer(("127.0.0.1", args.port), Handler).serve_forever()


if __name__ == "__main__":
    serve()
