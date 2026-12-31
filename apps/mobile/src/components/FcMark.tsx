import type { ColorValue } from "react-native";
import Svg, { Path } from "react-native-svg";
import { withUniwind } from "uniwind";

const ThemedSvg = withUniwind(Svg);

/** The letters of `assets/brand/fc-mark.svg`, cropped to them so they stay legible when small. */
export function FcMark(props: {
  readonly height: number;
  readonly color?: ColorValue;
  readonly colorClassName?: string;
}) {
  return (
    <ThemedSvg
      accessibilityLabel="fcode"
      height={props.height}
      width={(props.height * 454) / 272}
      viewBox="285 376 454 272"
      fill="currentColor"
      color={props.color}
      colorClassName={props.colorClassName}
    >
      <Path d="M285 380.5H467.7V431.8H352.7V480.6H460.8V532H352.7V643H285Z" />
      <Path d="M739 395.4C713.5 382.5 686 376 657 376C571.5 376 515.6 431 515.6 512C515.6 593 571.5 648.2 657 648.2C686 648.2 713.5 641.7 739 628.8V574.5C713.5 591 690 599 663.5 599C615.5 599 585.8 565 585.8 512C585.8 459 615.5 425.2 663.5 425.2C690 425.2 713.5 433 739 449.8Z" />
    </ThemedSvg>
  );
}
