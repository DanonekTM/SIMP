import { useEffect, useState } from "react";
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import ImageCard from "./ImageCard";
import { Image } from "@/types";
import { useToast } from "@/hooks/use-toast";
import ImageFilters, { DateRange, ImageType } from "./ImageFilters";
import { getImages, updateImagePrivacy, deleteImage } from "@/services/api";
import ImageCardSkeleton from "./ImageCardSkeleton";
import FileRow, { FileRowSkeleton } from "./FileRow";
import { Loader2, ImageIcon, FilterX } from "lucide-react";
import PrivacyDialog from "./PrivacyDialog";
import DeleteDialog from "./DeleteDialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { cn } from "@/lib/utils";
import { format } from "date-fns";

/** media = images + videos (Images page), file = download-only files (Files page) */
export type GridScope = "media" | "file";

interface ImageGridProps {
  scope: GridScope;
  isUploading: boolean;
}

const GRID_CLASS =
  "grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-4";

// Files are a list (no thumbnails to show), images and videos a grid of cards
const LIST_CLASS = "divide-y rounded-lg border bg-card";

// Remember how many items the last visit showed so a full page refresh renders
// the same number of skeletons and the page height doesn't jump when data arrives.
const countKey = (scope: GridScope) =>
  scope === "file" ? "simp:lastFileCount" : "simp:lastImageCount";
const readLastCount = (scope: GridScope) => {
  try {
    return Math.min(Number(localStorage.getItem(countKey(scope))) || 8, 24);
  } catch {
    return 8;
  }
};

// Local calendar day. toISOString() is UTC, which shifted the picked day back by one east of UTC.
const toDay = (d?: Date) => (d ? format(d, "yyyy-MM-dd") : undefined);

const ImageGrid = ({ scope, isUploading }: ImageGridProps) => {
  const [dateRange, setDateRange] = useState<DateRange>({
    from: undefined,
    to: undefined,
  });
  const [selectedType, setSelectedType] = useState<ImageType>("all");
  const [isPrivacyDialogOpen, setIsPrivacyDialogOpen] = useState(false);
  const [isDeleteDialogOpen, setIsDeleteDialogOpen] = useState(false);
  const [selectedImage, setSelectedImage] = useState<Image | null>(null);
  const [skeletonCount] = useState(() => readLastCount(scope));
  const { toast } = useToast();
  const queryClient = useQueryClient();

  const from = toDay(dateRange.from);
  const to = toDay(dateRange.to);
  const {
    data: images = [],
    isPending,
    isFetching,
    error,
    refetch,
  } = useQuery({
    queryKey: ["images", scope, selectedType, from, to],
    queryFn: () =>
      getImages(selectedType === "all" ? scope : selectedType, from, to),
    // Keep showing the current grid while a new filter loads instead of flashing skeletons
    placeholderData: keepPreviousData,
  });

  useEffect(() => {
    if (isPending) return;
    try {
      localStorage.setItem(countKey(scope), String(images.length));
    } catch {
      // storage unavailable (private mode); skeleton count just falls back to 8
    }
  }, [isPending, images.length, scope]);

  const refresh = () => queryClient.invalidateQueries({ queryKey: ["images"] });

  const handleTogglePrivacy = async (isPrivate: boolean) => {
    // the dialogs only open with an image selected
    try {
      await updateImagePrivacy(selectedImage!.id, isPrivate);
      await refresh();
      toast({
        title: isPrivate ? "Image is now private" : "Image is now public",
        description: isPrivate
          ? "Only the private link (copy it from the card) shows this image"
          : "This image is now visible to everyone",
      });
    } catch (error) {
      console.error("Error updating image privacy:", error);
      toast({
        title: "Error",
        description: (error as Error).message,
        variant: "destructive",
      });
    } finally {
      setSelectedImage(null);
    }
  };

  const handleDelete = async () => {
    try {
      await deleteImage(selectedImage!.id);
      await refresh();
      toast({
        title: "Success",
        description: "Image deleted successfully",
      });
    } catch (error) {
      console.error("Error deleting image:", error);
      toast({
        title: "Error",
        description: (error as Error).message,
        variant: "destructive",
      });
    } finally {
      setIsDeleteDialogOpen(false);
      setSelectedImage(null);
    }
  };

  const hasActiveFilters =
    dateRange.from !== undefined ||
    dateRange.to !== undefined ||
    selectedType !== "all";

  const handleClearFilters = () => {
    setDateRange({ from: undefined, to: undefined });
    setSelectedType("all");
  };

  const isList = scope === "file";
  const handlers = (image: Image) => ({
    onTogglePrivacy: () => {
      setSelectedImage(image);
      setIsPrivacyDialogOpen(true);
    },
    onDelete: () => {
      setSelectedImage(image);
      setIsDeleteDialogOpen(true);
    },
  });

  let content;
  if (isPending) {
    const skeletons = Array.from({ length: Math.max(skeletonCount, 1) }, (_, i) =>
      isList ? <FileRowSkeleton key={i} /> : <ImageCardSkeleton key={i} />
    );
    content = isList ? (
      <ul className={LIST_CLASS} aria-label="Loading files">{skeletons}</ul>
    ) : (
      <div className={GRID_CLASS}>{skeletons}</div>
    );
  } else if (error && images.length === 0) {
    content = (
      <div className="flex flex-col items-center justify-center h-64 text-center">
        <p className="text-lg font-medium text-destructive mb-2">
          {error.message}
        </p>
        <Button variant="link" onClick={() => refetch()}>
          Try again
        </Button>
      </div>
    );
  } else if (images.length === 0) {
    content = (
      <div
        className={cn(
          "flex items-center justify-center w-full",
          hasActiveFilters ? "h-[50vh]" : "h-[70vh]"
        )}
      >
        <Card className="w-full h-full bg-muted/30 flex items-center justify-center">
          <CardContent className="flex flex-col items-center justify-center text-center p-8 space-y-4 max-w-md">
            {hasActiveFilters ? (
              <>
                <FilterX className="h-12 w-12 text-muted-foreground/60" />
                <h3 className="text-lg font-medium">
                  No images match your filters
                </h3>
                <p className="text-muted-foreground text-sm">
                  Try adjusting your filter criteria or clear all filters
                </p>
              </>
            ) : isUploading ? (
              <>
                <Loader2 className="h-16 w-16 text-muted-foreground/60 animate-spin" />
                <h3 className="text-lg font-medium">Uploading your image...</h3>
                <p className="text-muted-foreground text-sm">
                  Your image will appear here once uploaded
                </p>
              </>
            ) : (
              <>
                <ImageIcon className="h-16 w-16 text-muted-foreground/60" />
                <h3 className="text-lg font-medium">
                  {scope === "file" ? "No files found" : "No images found"}
                </h3>
                <p className="text-muted-foreground text-sm">
                  {scope === "file"
                    ? "PSD, XCF, TIFF and other download-only files appear here"
                    : "Images and videos will appear here after uploading"}
                </p>
              </>
            )}
          </CardContent>
        </Card>
      </div>
    );
  } else if (isList) {
    content = (
      <ul
        className={cn(LIST_CLASS, "transition-opacity", isFetching && "opacity-60")}
        aria-label="Files"
        aria-busy={isFetching}
      >
        {images.map((image) => (
          <FileRow key={image.id} image={image} {...handlers(image)} />
        ))}
      </ul>
    );
  } else {
    content = (
      <div
        className={cn(GRID_CLASS, "transition-opacity", isFetching && "opacity-60")}
        aria-busy={isFetching}
      >
        {images.map((image) => (
          <ImageCard key={image.id} image={image} {...handlers(image)} />
        ))}
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* Always mounted so the filter bar never jumps in/out between states */}
      <ImageFilters
        dateRange={dateRange}
        setDateRange={setDateRange}
        selectedType={selectedType}
        setSelectedType={setSelectedType}
        onClear={handleClearFilters}
        showTypeFilter={scope === "media"}
      />
      {content}

      <PrivacyDialog
        open={isPrivacyDialogOpen}
        onOpenChange={setIsPrivacyDialogOpen}
        isPrivate={selectedImage?.isPrivate ?? false}
        onConfirm={handleTogglePrivacy}
      />

      <DeleteDialog
        open={isDeleteDialogOpen}
        onOpenChange={setIsDeleteDialogOpen}
        onConfirm={handleDelete}
      />
    </div>
  );
};

export default ImageGrid;
