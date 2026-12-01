import { Card, CardContent, CardFooter } from "@/components/ui/card";
import { Image as ImageType } from "@/types";
import { Eye, Lock } from "lucide-react";
import { Link } from "react-router-dom";
import UploadPreview from "./UploadPreview";
import UploadActions from "./UploadActions";
import { formatSize, formatViews } from "./format";

interface ImageCardProps {
  image: ImageType;
  onTogglePrivacy: () => void;
  onDelete: () => void;
}

const ImageCard = ({ image, onTogglePrivacy, onDelete }: ImageCardProps) => (
  <Card className="overflow-hidden transition-all hover:shadow-md group">
    <CardContent className="p-0 relative aspect-square">
      {/* the whole preview opens the statistics page */}
      <Link
        to={`/dashboard/images/${image.id}`}
        aria-label={`Statistics for ${image.filename}`}
        className="block h-full w-full focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
      >
        <UploadPreview image={image} className="object-cover" />
      </Link>

      <div className="pointer-events-none absolute top-2 left-2 bg-black/70 text-white rounded-full px-2 py-1 flex items-center gap-1.5 text-xs">
        <Eye className="h-3 w-3" />
        <span>{formatViews(image.views)}</span>
      </div>

      {image.isPrivate && (
        <div className="pointer-events-none absolute top-2 right-2 bg-black/70 text-white rounded-full p-1.5">
          <Lock className="h-3 w-3" />
        </div>
      )}

      <div className="pointer-events-none absolute inset-0 bg-linear-to-t from-black/70 to-transparent flex flex-col justify-end p-2 text-white shadow-[inset_0_-2px_4px_rgba(0,0,0,0.2)] opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity">
        <h3 className="font-medium text-xs truncate">{image.filename}</h3>
        <p className="text-[10px] opacity-80">
          {new Date(image.uploadedAt).toLocaleDateString()} • {formatSize(image.size)}
        </p>
      </div>
    </CardContent>

    <CardFooter className="p-3 bg-muted/30 border-t">
      <UploadActions
        image={image}
        onTogglePrivacy={onTogglePrivacy}
        onDelete={onDelete}
        className="w-full justify-between"
      />
    </CardFooter>
  </Card>
);

export default ImageCard;
