import type { ColorValue } from "react-native";
import Svg, { Path } from "react-native-svg";
import { withUniwind } from "uniwind";

const ThemedSvg = withUniwind(Svg);

/** The symbol of `assets/brand/lokal-mark.svg`, cropped to its ink bounds so it stays legible when small. */
export function LokalMark(props: {
  readonly height: number;
  readonly color?: ColorValue;
  readonly colorClassName?: string;
}) {
  return (
    <ThemedSvg
      accessibilityLabel="Lokal"
      height={props.height}
      width={(props.height * 428) / 410}
      viewBox="42 42 428 410"
      fill="currentColor"
      color={props.color}
      colorClassName={props.colorClassName}
    >
      <Path
        d="M76 236 256 76 436 236"
        fill="none"
        stroke="currentColor"
        strokeWidth={68}
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <Path
        fillRule="evenodd"
        d="M256 168 388 285V410a42 42 0 0 1-42 42H166a42 42 0 0 1-42-42V285ZM180.0 312.0a26.0 26.0 0 0 1 52 0v42a26.0 26.0 0 0 1-52 0ZM280.0 312.0a26.0 26.0 0 0 1 52 0v42a26.0 26.0 0 0 1-52 0Z"
      />
    </ThemedSvg>
  );
}
