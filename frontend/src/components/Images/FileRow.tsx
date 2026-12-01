import { Image } from "@/types";
import { Eye, FileArchive, Lock } from "lucide-react";
import { Link } from "react-router-dom";
import { Skeleton } from "@/components/ui/skeleton";
import UploadActions from "./UploadActions";
import { formatSize, formatViews } from "./format";

interface FileRowProps {
  image: Image;
  onTogglePrivacy: () => void;
  onDelete: () => void;
}

// Fixed height so the skeleton and the loaded list are the same size.
const ROW = "flex h-16 items-center gap-3 px-3 sm:px-4";

// One download-only file (Files page). Browsers can't preview these, so the row
// shows the type, size, date and views instead of a thumbnail.
const FileRow = ({ image, onTogglePrivacy, onDelete }: FileRowProps) => (
  <li className={ROW}>
    <div
      className="hidden h-10 w-10 shrink-0 flex-col items-center justify-center rounded-md bg-muted text-muted-foreground sm:flex"
      aria-hidden="true"
    >
      <FileArchive className="h-4 w-4" />
      <span className="max-w-full truncate px-0.5 text-[9px] font-semibold uppercase leading-3">
        {image.extension}
      </span>
    </div>
    <div className="min-w-0 flex-1">
      <Link
        to={`/dashboard/images/${image.id}`}
        className="flex items-center gap-1.5 font-medium hover:underline"
        title={`Statistics for ${image.filename}`}
      >
        <span className="truncate">{image.filename}</span>
        {image.isPrivate && <Lock className="h-3 w-3 shrink-0 text-muted-foreground" aria-label="Private" />}
      </Link>
      <p className="flex items-center gap-1 truncate text-xs text-muted-foreground">
        {formatSize(image.size)} • {new Date(image.uploadedAt).toLocaleDateString()} •
        <Eye className="h-3 w-3" aria-label="Views" /> {formatViews(image.views)}
      </p>
    </div>
    <UploadActions image={image} onTogglePrivacy={onTogglePrivacy} onDelete={onDelete} className="shrink-0 gap-0 sm:gap-2" />
  </li>
);

export const FileRowSkeleton = () => (
  <li className={ROW}>
    <Skeleton className="hidden h-10 w-10 shrink-0 rounded-md sm:block" />
    <div className="min-w-0 flex-1 space-y-1.5">
      <Skeleton className="h-4 w-48 max-w-full" />
      <Skeleton className="h-3 w-32 max-w-full" />
    </div>
    <Skeleton className="h-8 w-32 shrink-0 rounded-full sm:w-[152px]" />
  </li>
);

export default FileRow;
