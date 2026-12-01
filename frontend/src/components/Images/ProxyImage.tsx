import { useState } from "react";
import { ImageOff } from "lucide-react";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";

interface ProxyImageProps {
  uuid: string;
  extension: string;
  alt: string;
  className?: string;
}

// Fills its parent, which must have a fixed size/aspect ratio so nothing shifts while loading.
// The admin session cookie authorises /api/proxy, so a plain <img> works: the browser
// lazy-loads, decodes off-thread and caches it (no blob fetch + object URL per render).
const ProxyImage = ({ uuid, extension, alt, className }: ProxyImageProps) => {
  const [status, setStatus] = useState<"loading" | "loaded" | "error">(
    "loading"
  );

  if (status === "error") {
    return (
      <div className="flex h-full w-full items-center justify-center bg-muted text-muted-foreground">
        <ImageOff className="h-8 w-8" aria-label="Image failed to load" />
      </div>
    );
  }

  return (
    <div className="relative h-full w-full">
      {status === "loading" && (
        <Skeleton className="absolute inset-0 rounded-none" />
      )}
      <img
        src={`/api/proxy/${uuid}.${extension}`}
        alt={alt}
        loading="lazy"
        decoding="async"
        onLoad={() => setStatus("loaded")}
        onError={() => setStatus("error")}
        className={cn(
          "h-full w-full transition-opacity duration-300",
          status === "loaded" ? "opacity-100" : "opacity-0",
          className
        )}
      />
    </div>
  );
};

export default ProxyImage;
