import { Button } from "@/components/ui/button";
import { Image } from "@/types";
import { Lock, Unlock, Trash2, ExternalLink, Link as LinkIcon } from "lucide-react";
import { useToast } from "@/hooks/use-toast";
import { cn } from "@/lib/utils";

interface UploadActionsProps {
  image: Image;
  onTogglePrivacy: () => void;
  onDelete: () => void;
  className?: string;
}

const ICON_BUTTON = "h-8 w-8 rounded-full transition-colors";

// Privacy, copy link, open and delete: the same four actions on image cards and file rows.
const UploadActions = ({ image, onTogglePrivacy, onDelete, className }: UploadActionsProps) => {
  const { toast } = useToast();
  // image.url comes from the server and already carries the key for private uploads
  const link = `${window.location.origin}${image.url}`;

  const handleCopy = () => {
    navigator.clipboard.writeText(link);
    toast({
      title: "Link copied!",
      description: "The link has been copied to your clipboard.",
    });
  };

  return (
    <div className={cn("flex items-center gap-2", className)}>
      <Button
        variant="ghost"
        size="icon"
        onClick={onTogglePrivacy}
        className={cn(ICON_BUTTON, "hover:bg-orange-100 hover:text-orange-600 dark:hover:bg-orange-900/30 dark:hover:text-orange-400")}
        title={image.isPrivate ? "Make Public" : "Make Private"}
        aria-label={image.isPrivate ? "Make Public" : "Make Private"}
      >
        {image.isPrivate ? <Unlock className="h-4 w-4" /> : <Lock className="h-4 w-4" />}
      </Button>
      <Button
        variant="ghost"
        size="icon"
        onClick={handleCopy}
        className={cn(ICON_BUTTON, "hover:bg-blue-100 hover:text-blue-600 dark:hover:bg-blue-900/30 dark:hover:text-blue-400")}
        title="Copy Link"
        aria-label="Copy Link"
      >
        <LinkIcon className="h-4 w-4" />
      </Button>
      <Button
        asChild
        variant="ghost"
        size="icon"
        className={cn(ICON_BUTTON, "hover:bg-purple-100 hover:text-purple-600 dark:hover:bg-purple-900/30 dark:hover:text-purple-400")}
      >
        {/* the same link Copy Link gives, so it shows exactly what a visitor gets */}
        <a href={link} target="_blank" rel="noopener noreferrer" title="Open" aria-label="Open">
          <ExternalLink className="h-4 w-4" />
        </a>
      </Button>
      <Button
        variant="ghost"
        size="icon"
        onClick={onDelete}
        className={cn(ICON_BUTTON, "hover:bg-destructive hover:text-destructive-foreground")}
        title="Delete"
        aria-label="Delete"
      >
        <Trash2 className="h-4 w-4" />
      </Button>
    </div>
  );
};

export default UploadActions;
