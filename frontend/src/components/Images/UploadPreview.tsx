import { FileArchive, Play } from "lucide-react";
import ProxyImage from "./ProxyImage";
import { Image } from "@/types";
import { cn } from "@/lib/utils";

interface UploadPreviewProps {
  image: Image;
  className?: string;
  /** Details page: a playable video. Grid: a muted first frame with a play badge. */
  controls?: boolean;
}

// How an upload looks in the admin UI, by kind (see backend/internal/filetypes).
// Fills its parent, which must have a fixed size/aspect ratio.
const UploadPreview = ({ image, className, controls = false }: UploadPreviewProps) => {
  const src = `/api/proxy/${image.uuid}.${image.extension}`;

  if (image.kind === "video") {
    return (
      <div className="relative h-full w-full bg-black">
        <video
          src={src}
          aria-label={image.filename}
          controls={controls}
          muted={!controls}
          playsInline
          preload="metadata"
          className={cn("h-full w-full", className)}
        />
        {!controls && (
          <Play
            className="pointer-events-none absolute bottom-2 right-2 h-5 w-5 text-white drop-shadow"
            aria-hidden="true"
          />
        )}
      </div>
    );
  }

  if (image.kind === "file") {
    // TIFF, PSD, XCF, MPEG and custom types: browsers can't render them
    return (
      <div
        role="img"
        aria-label={image.filename}
        className="flex h-full w-full flex-col items-center justify-center gap-2 bg-muted text-muted-foreground"
      >
        <FileArchive className="h-10 w-10" aria-hidden="true" />
        <span className="text-sm font-semibold uppercase">.{image.extension}</span>
      </div>
    );
  }

  return (
    <ProxyImage
      uuid={image.uuid}
      extension={image.extension}
      alt={image.filename}
      className={className}
    />
  );
};

export default UploadPreview;
