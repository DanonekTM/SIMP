import { useState, useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
// Not lazy: this page is already a lazy route chunk, and a second Suspense
// fallback (spinner -> skeleton -> grid) made the layout jump on every load.
import ImageGrid, { GridScope } from "@/components/Images/ImageGrid";
import { UploadCloud } from "lucide-react";
import { useToast } from "@/hooks/use-toast";
import { uploadImage, getConfig } from "@/services/api";

const UNITS: Record<string, number> = {
  B: 1,
  KB: 1024,
  MB: 1024 ** 2,
  GB: 1024 ** 3,
  TB: 1024 ** 4,
};

// "10MB" -> bytes, same format as max_file_size in config.yaml. Unparsable values fall back to 1MB.
const parseFileSize = (sizeStr: string): number => {
  const match = sizeStr.trim().toUpperCase().match(/^(\d+(?:\.\d+)?)\s*([KMGT]?B)$/);
  return match ? parseFloat(match[1]) * UNITS[match[2]] : UNITS.MB;
};

const extensionOf = (name: string) =>
  name.includes(".") ? name.split(".").pop()!.toLowerCase() : "";

const PAGES: Record<GridScope, { title: string; description: string }> = {
  media: {
    title: "Images",
    description: "Manage your hosted images and videos and view their statistics",
  },
  file: {
    title: "Files",
    description: "Files browsers can't display (PSD, XCF, TIFF, ...) are shared as downloads",
  },
};

// One upload button for every type; the grid below shows this page's scope.
const Images = ({ scope = "media" }: { scope?: GridScope }) => {
  const { toast } = useToast();
  const [isUploading, setIsUploading] = useState(false);
  const queryClient = useQueryClient();
  const [maxFileSize, setMaxFileSize] = useState("1MB");
  // null until the config arrives: then the server is the only check
  const [allowed, setAllowed] = useState<string[] | null>(null);

  useEffect(() => {
    getConfig()
      .then((config) => {
        setMaxFileSize(config.max_file_size);
        setAllowed(config.allowed_extensions);
      })
      .catch((error) => console.error("Failed to fetch config:", error));
  }, []);

  const handleFileChange = async (event: React.ChangeEvent<HTMLInputElement>) => {
    const input = event.target;
    const file = input.files?.[0];
    input.value = ""; // allow picking the same file again
    if (!file) return;

    const ext = extensionOf(file.name);
    if (allowed && !allowed.includes(ext)) {
      toast({
        title: "File type not allowed",
        description: `Allowed: ${allowed.map((e) => "." + e).join(", ")}`,
        variant: "destructive",
      });
      return;
    }

    if (file.size > parseFileSize(maxFileSize)) {
      toast({
        title: "File too large",
        description: `Please upload a file smaller than ${maxFileSize}.`,
        variant: "destructive",
      });
      return;
    }

    setIsUploading(true);
    try {
      const uploaded = await uploadImage(file);
      await queryClient.invalidateQueries({ queryKey: ["images"] });
      const elsewhere = (uploaded.kind === "file") !== (scope === "file");
      toast({
        title: "Success",
        description: elsewhere
          ? `Uploaded! You'll find it under ${uploaded.kind === "file" ? "Files" : "Images"}.`
          : "Uploaded successfully!",
      });
    } catch (error) {
      console.error("Upload error:", error);
      toast({
        title: "Upload failed",
        description: (error as Error).message,
        variant: "destructive",
      });
    } finally {
      setIsUploading(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-4 mb-8">
        <div>
          <h1 className="text-3xl font-bold tracking-tight">{PAGES[scope].title}</h1>
          <p className="text-muted-foreground">{PAGES[scope].description}</p>
        </div>
        <div className="relative">
          <input
            type="file"
            // explicit extensions: "image/jpeg" made the OS picker offer .jfif/.pjpeg/.pjp too
            accept={allowed?.map((e) => "." + e).join(",")}
            onChange={handleFileChange}
            className="absolute inset-0 w-full h-full opacity-0 cursor-pointer"
            disabled={isUploading}
            aria-label="Upload file"
          />
          <Button disabled={isUploading} tabIndex={-1}>
            <UploadCloud className="mr-2 h-4 w-4" />
            {isUploading ? "Uploading..." : "Upload New"}
          </Button>
        </div>
      </div>

      <ImageGrid scope={scope} isUploading={isUploading} />
    </div>
  );
};

export default Images;
